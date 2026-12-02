package collector

import (
	"context"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

type WirelessAP struct {
	MAC, Name, ManagementIP string
	OperationState, Clients *int
}

type WirelessSnapshot struct {
	Status, Reason string
	APs            []WirelessAP
}

type wirelessStore interface {
	WirelessControllerIDs(context.Context) (map[int64]bool, error)
	SaveWirelessSnapshot(context.Context, int64, time.Time, WirelessSnapshot) error
}

// Only one controller is polled at a time. Wireless walks do not consume
// the ordinary interface and topology worker pool.
func (engine Engine) runWireless(ctx context.Context, store wirelessStore) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	due := map[int64]time.Time{}
	for ctx.Err() == nil {
		listCtx, cancel := context.WithTimeout(ctx, engine.DatabaseTimeout)
		ids, err := store.WirelessControllerIDs(listCtx)
		var devices []Device
		if err == nil && len(ids) > 0 {
			devices, err = engine.Store.ListEnabledDevices(listCtx)
		}
		cancel()
		if err != nil {
			log.Printf("list wireless controllers: %v", err)
		} else {
			for id := range due {
				if !ids[id] {
					delete(due, id)
				}
			}
		}
		for _, device := range devices {
			if ctx.Err() != nil {
				return
			}
			if !ids[device.ID] || time.Now().Before(due[device.ID]) {
				continue
			}
			at := time.Now().UTC()
			due[device.ID] = at.Add(3 * time.Minute)
			queryCtx, stop := context.WithTimeout(ctx, 30*time.Second)
			client := engine.snmpClient(device)
			client.Context = queryCtx
			snapshot := WirelessSnapshot{Status: "failed"}
			if err := client.Connect(); err != nil {
				snapshot.Reason = err.Error()
			} else {
				snapshot = readH3CWireless(func(oid string, visit func(gosnmp.SnmpPDU) error) error {
					return walkColumn(client, oid, visit)
				})
				client.Conn.Close()
			}
			stop()
			saveCtx, stopSave := context.WithTimeout(ctx, engine.DatabaseTimeout)
			if err := store.SaveWirelessSnapshot(saveCtx, device.ID, at, snapshot); err != nil {
				log.Printf("save wireless controller=%d: %v", device.ID, err)
			}
			stopSave()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

const h3cAPStatus = ".1.3.6.1.4.1.25506.2.75.2.1.1.1"
const h3cAPCurrent = ".1.3.6.1.4.1.25506.2.75.2.1.2.1"

type wirelessWalk func(string, func(gosnmp.SnmpPDU) error) error

func readH3CWireless(walk wirelessWalk) WirelessSnapshot {
	column := func(oid string) (map[string]any, error) {
		rows := map[string]any{}
		err := walk(oid, func(pdu gosnmp.SnmpPDU) error {
			full := oidKey(pdu.Name)
			prefix := oidKey(oid) + "."
			if strings.HasPrefix(full, prefix) && pdu.Type != gosnmp.NoSuchObject && pdu.Type != gosnmp.NoSuchInstance && pdu.Type != gosnmp.EndOfMibView {
				rows[strings.TrimPrefix(full, prefix)] = pdu.Value
			}
			return nil
		})
		return rows, err
	}
	macs, err := column(h3cAPStatus + ".3")
	if err != nil {
		return WirelessSnapshot{Status: "failed", Reason: fmt.Sprintf("AP MAC: %v", err)}
	}
	if len(macs) == 0 {
		return WirelessSnapshot{Status: "empty", Reason: "AP MAC 表为空或当前 SNMP 视图不可读"}
	}
	states, err := column(h3cAPStatus + ".4")
	if err != nil {
		return WirelessSnapshot{Status: "failed", Reason: fmt.Sprintf("AP 状态: %v", err)}
	}
	snapshot := WirelessSnapshot{Status: "success"}
	ips, ipErr := column(h3cAPStatus + ".2")
	currentMACs, macErr := column(h3cAPCurrent + ".3")
	names, nameErr := column(h3cAPCurrent + ".8")
	counts, countErr := column(h3cAPCurrent + ".7")
	markPartial := func(reason string) {
		snapshot.Status = "partial"
		snapshot.Reason = reason
	}
	if ipErr != nil || macErr != nil || nameErr != nil || countErr != nil {
		markPartial("部分 AP 地址、名称或客户端数不可读")
	}
	currentIndex := map[string]string{}
	if macErr == nil {
		for index, value := range currentMACs {
			if mac := wirelessMAC(value); mac != "" {
				currentIndex[mac] = index
			}
		}
	}
	byMAC := map[string]WirelessAP{}
	for index, value := range macs {
		mac := wirelessMAC(value)
		if mac == "" {
			markPartial("存在无法解析的 AP MAC")
			continue
		}
		ap := WirelessAP{MAC: mac, OperationState: wirelessInteger(states[index], 1, 5)}
		if ap.OperationState == nil {
			markPartial("部分 AP 缺少可识别的运行状态")
		}
		if ipErr == nil {
			if ip := net.ParseIP(strings.TrimSpace(snmpValueText(ips[index]))); ip != nil && !ip.IsUnspecified() {
				ap.ManagementIP = ip.String()
			}
		}
		if current := currentIndex[mac]; current != "" {
			if nameErr == nil {
				ap.Name = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(snmpValueText(names[current]), "�"), "\x00", ""))
			}
			if countErr == nil {
				ap.Clients = wirelessInteger(counts[current], 0, 2147483647)
			}
		}
		if ap.OperationState != nil && *ap.OperationState == 5 && ap.Clients == nil {
			markPartial("部分在线 AP 的客户端数不可读")
		}
		if _, exists := byMAC[mac]; exists {
			markPartial("AP MAC 重复")
			continue
		}
		byMAC[mac] = ap
	}
	for _, ap := range byMAC {
		snapshot.APs = append(snapshot.APs, ap)
	}
	return snapshot
}

func wirelessMAC(value any) string {
	if raw, ok := value.([]byte); ok && len(raw) == 6 {
		if raw[0]&1 != 0 || string(raw) == "\x00\x00\x00\x00\x00\x00" {
			return ""
		}
		return net.HardwareAddr(raw).String()
	}
	return ""
}

func wirelessInteger(value any, minValue, maxValue int) *int {
	if value == nil {
		return nil
	}
	n, err := strconv.Atoi(snmpValueText(value))
	if err != nil || n < minValue || n > maxValue {
		return nil
	}
	return &n
}
