package collector

import (
	"errors"
	"testing"

	"github.com/gosnmp/gosnmp"
)

func TestH3CWirelessMatchesTablesByMAC(t *testing.T) {
	mac := []byte{2, 0, 0, 0, 0, 1}
	columns := map[string]gosnmp.SnmpPDU{
		h3cAPStatus + ".3":  {Name: h3cAPStatus + ".3.1.68", Type: gosnmp.OctetString, Value: mac},
		h3cAPStatus + ".4":  {Name: h3cAPStatus + ".4.1.68", Type: gosnmp.Integer, Value: 5},
		h3cAPStatus + ".2":  {Name: h3cAPStatus + ".2.1.68", Type: gosnmp.IPAddress, Value: "192.0.2.21"},
		h3cAPCurrent + ".3": {Name: h3cAPCurrent + ".3.1.98", Type: gosnmp.OctetString, Value: mac},
		h3cAPCurrent + ".7": {Name: h3cAPCurrent + ".7.1.98", Type: gosnmp.Integer, Value: 0},
		h3cAPCurrent + ".8": {Name: h3cAPCurrent + ".8.1.98", Type: gosnmp.OctetString, Value: []byte("LAB-AP")},
	}
	for _, unavailable := range []string{"", h3cAPCurrent + ".7", h3cAPStatus + ".4"} {
		result := readH3CWireless(func(oid string, visit func(gosnmp.SnmpPDU) error) error {
			if unavailable == oid {
				return errors.New("SNMP timeout")
			}
			return visit(columns[oid])
		})
		if unavailable == h3cAPStatus+".4" {
			if result.Status != "failed" || len(result.APs) != 0 {
				t.Fatalf("unexpected partial inventory: %+v", result)
			}
			continue
		}
		if len(result.APs) != 1 {
			t.Fatalf("unexpected APs: %+v", result)
		}
		ap := result.APs[0]
		if ap.Name != "LAB-AP" || ap.ManagementIP != "192.0.2.21" || ap.OperationState == nil || *ap.OperationState != 5 {
			t.Fatalf("incorrect AP: %+v", ap)
		}
		if unavailable == "" && (result.Status != "success" || ap.Clients == nil || *ap.Clients != 0) {
			t.Fatalf("zero count lost: %+v", result)
		}
		if unavailable != "" && (result.Status != "partial" || ap.Clients != nil) {
			t.Fatalf("failed count should be unknown: %+v", result)
		}
	}
}
