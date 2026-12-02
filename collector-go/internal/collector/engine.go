package collector

import (
	"context"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gosnmp/gosnmp"
	"snmp-monitor/collector-go/internal/mailconfig"
	"snmp-monitor/collector-go/internal/wecomconfig"
)

type Store interface {
	ListEnabledDevices(context.Context) ([]Device, error)
	ListMetrics(context.Context, int64) ([]MetricDefinition, error)
	SaveSamples(context.Context, []MetricSample) error
	UpsertInterface(context.Context, InterfaceInfo) (int64, error)
	SaveInterfaceSamples(context.Context, []InterfaceMetricSample) error
	SaveNeighbors(context.Context, int64, []NeighborInfo) error
	ListAlertRules(context.Context) ([]AlertRule, error)
	UpsertAlertEvent(context.Context, AlertEvent) (int64, bool, error)
	ResolveAlertEvent(context.Context, int64, int64, int64, string) (*AlertEvent, error)
	InterfaceNotificationFollowed(context.Context, int64) (bool, error)
	RecordNotificationDecision(context.Context, int64, string, string, string, []AlertNotification) error
	CleanupOldData(context.Context, RetentionPolicy) (CleanupStats, error)
	RollupSamples(context.Context, RollupPolicy) (RollupStats, error)
}

type Engine struct {
	Store              Store
	Interval           time.Duration
	CleanupInterval    time.Duration
	RetentionPolicy    RetentionPolicy
	RollupPolicy       RollupPolicy
	Timeout            time.Duration
	DeviceTimeout      time.Duration
	NeighborInterval   time.Duration
	NeighborTimeout    time.Duration
	RefreshInterval    time.Duration
	DatabaseTimeout    time.Duration
	MaintenanceTimeout time.Duration
	Retries            int
	WorkerCount        int
	MaxRepetitions     uint32
	DefaultCommunity   string
	Notifications      NotificationSettings
	StorageGuard       StorageGuard
}

func (engine Engine) cleanupOldData(ctx context.Context) {
	stats, err := engine.Store.CleanupOldData(ctx, engine.RetentionPolicy)
	if err != nil {
		log.Printf("cleanup old data failed: %v", err)
		return
	}
	if stats.MetricSamples > 0 ||
		stats.InterfaceSamples > 0 ||
		stats.RollupSamples > 0 ||
		stats.ResolvedAlerts > 0 ||
		stats.AlertNotifications > 0 ||
		stats.DiscoveryJobs > 0 ||
		stats.EndpointObservations > 0 {
		log.Printf(
			"cleanup old data completed: metric_samples=%d interface_samples=%d rollup_samples=%d resolved_alerts=%d alert_notifications=%d discovery_jobs=%d endpoint_observations=%d",
			stats.MetricSamples,
			stats.InterfaceSamples,
			stats.RollupSamples,
			stats.ResolvedAlerts,
			stats.AlertNotifications,
			stats.DiscoveryJobs,
			stats.EndpointObservations,
		)
	}
}

func (engine Engine) rollupSamples(ctx context.Context) {
	stats, err := engine.Store.RollupSamples(ctx, engine.RollupPolicy)
	if err != nil {
		log.Printf("rollup samples failed: %v", err)
		return
	}
	if stats.MetricSamples > 0 || stats.InterfaceSamples > 0 {
		log.Printf(
			"rollup samples completed: metric_rollups=%d interface_rollups=%d bucket_seconds=%d lookback=%s",
			stats.MetricSamples,
			stats.InterfaceSamples,
			engine.RollupPolicy.BucketSeconds,
			engine.RollupPolicy.LookbackWindow,
		)
	}
}

func (engine Engine) collectDevice(ctx context.Context, device Device, metrics []MetricDefinition) ([]MetricSample, []InterfaceMetricSample, []MetricScan) {
	scalarMetrics := make([]MetricDefinition, 0, len(metrics))
	walkMetrics := make([]MetricDefinition, 0, len(metrics))
	interfaceMetrics := make([]MetricDefinition, 0, len(metrics))
	for _, metric := range metrics {
		switch metric.MetricKind {
		case "interface":
			interfaceMetrics = append(interfaceMetrics, metric)
		case "walk":
			walkMetrics = append(walkMetrics, metric)
		default:
			scalarMetrics = append(scalarMetrics, metric)
		}
	}

	client := engine.snmpClient(device)
	client.Context = ctx
	if err := client.Connect(); err != nil {
		log.Printf("connect %s failed: %v", device.Host, err)
		return nil, nil, failedMetricScans(device, metrics, err)
	}
	defer client.Conn.Close()
	// Unreachable devices should not spend a full cycle walking every interface column.
	if _, err := client.Get([]string{".1.3.6.1.2.1.1.2.0"}); err != nil {
		log.Printf("probe %s failed: %v", device.Host, err)
		return nil, nil, failedMetricScans(device, metrics, err)
	}

	samples, scans := engine.collectScalarMetrics(device, client, scalarMetrics)
	walkSamples, walkScans := engine.collectWalkMetrics(device, client, walkMetrics)
	samples = append(samples, walkSamples...)
	scans = append(scans, walkScans...)
	interfaceSamples, interfaceScans := engine.collectInterfaceMetrics(ctx, device, client, interfaceMetrics)
	scans = append(scans, interfaceScans...)
	return samples, interfaceSamples, scans
}

func failedMetricScans(device Device, metrics []MetricDefinition, cause error) []MetricScan {
	now := time.Now().UTC()
	message := "SNMP 设备探测失败"
	if cause != nil {
		message = cause.Error()
	}
	scans := make([]MetricScan, 0, len(metrics))
	for _, metric := range metrics {
		oid := metric.TableOID
		if oid == "" {
			oid = metric.OID
		}
		scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: oid, Status: "failed", Reason: message, CheckedAt: now})
	}
	return scans
}

func (engine Engine) collectScalarMetrics(device Device, client *gosnmp.GoSNMP, metrics []MetricDefinition) ([]MetricSample, []MetricScan) {
	if len(metrics) == 0 {
		return nil, nil
	}

	oids := make([]string, 0, len(metrics))
	metricByOID := make(map[string]MetricDefinition, len(metrics))
	for _, metric := range metrics {
		oids = append(oids, metric.OID)
		metricByOID[oidKey(metric.OID)] = metric
	}

	result, err := client.Get(oids)
	now := time.Now().UTC()
	if err != nil {
		log.Printf("get %s failed: %v", device.Host, err)
		scans := make([]MetricScan, 0, len(metrics))
		for _, metric := range metrics {
			scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: metric.OID, Status: "failed", Reason: err.Error(), CheckedAt: now})
		}
		return nil, scans
	}

	samples := make([]MetricSample, 0, len(result.Variables))
	seen := make(map[int64]bool, len(metrics))
	scans := make([]MetricScan, 0, len(metrics))
	for _, variable := range result.Variables {
		metric, ok := metricByOID[oidKey(variable.Name)]
		if !ok {
			continue
		}
		if variable.Type == gosnmp.NoSuchObject || variable.Type == gosnmp.NoSuchInstance || variable.Type == gosnmp.EndOfMibView {
			scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: metric.OID, Status: "unsupported", Reason: "设备未提供此 OID 或当前 SNMP 视图不可见", CheckedAt: now})
			seen[metric.ID] = true
			continue
		}
		samples = append(samples, MetricSample{
			DeviceID:   device.ID,
			MetricID:   metric.ID,
			MetricName: metric.Name,
			Value:      scaledSNMPValueText(metric, variable.Value),
			CreatedAt:  now,
		})
		scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: metric.OID, Status: "success", Reason: "GET 成功", ReadCount: 1, CheckedAt: now, LastSuccessAt: now})
		seen[metric.ID] = true
	}
	for _, metric := range metrics {
		if !seen[metric.ID] {
			scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: metric.OID, Status: "failed", Reason: "SNMP 响应中缺少请求的 OID", CheckedAt: now})
		}
	}
	return samples, scans
}

type metricWalker interface {
	BulkWalk(string, gosnmp.WalkFunc) error
	Walk(string, gosnmp.WalkFunc) error
}

func (engine Engine) collectWalkMetrics(device Device, client metricWalker, metrics []MetricDefinition) ([]MetricSample, []MetricScan) {
	if len(metrics) == 0 {
		return nil, nil
	}

	now := time.Now().UTC()
	samples := make([]MetricSample, 0, len(metrics))
	scans := make([]MetricScan, 0, len(metrics))
	for _, metric := range metrics {
		tableOID := metric.TableOID
		if tableOID == "" {
			tableOID = metric.OID
		}

		readCount := 0
		values := make([]float64, 0)
		walkFn := func(variable gosnmp.SnmpPDU) error {
			if variable.Type == gosnmp.NoSuchObject || variable.Type == gosnmp.NoSuchInstance || variable.Type == gosnmp.EndOfMibView {
				return nil
			}
			readCount++
			value, ok := snmpNumericValue(variable.Value)
			if !ok {
				return nil
			}
			values = append(values, value)
			return nil
		}

		walkErr := client.BulkWalk(tableOID, walkFn)
		statusReason := "完整 Walk 成功"
		if walkErr != nil {
			bulkRead := readCount
			readCount = 0
			values = values[:0]
			log.Printf("bulk walk %s %s failed, fallback to walk: %v", device.Host, tableOID, walkErr)
			walkErr = client.Walk(tableOID, walkFn)
			if walkErr != nil {
				log.Printf("walk %s %s failed: %v", device.Host, tableOID, walkErr)
				scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: tableOID, Status: "failed", Reason: walkErr.Error(), ReadCount: max(bulkRead, readCount), CheckedAt: now})
				continue
			}
			statusReason = "BulkWalk 失败，Walk 回退成功"
		}
		if len(values) == 0 {
			status, reason := "empty", "完整查询成功但没有数值"
			if readCount > 0 {
				status, reason = "failed", "读取到的记录均无法转换为数值"
			}
			scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: tableOID, Status: status, Reason: reason, ReadCount: readCount, CheckedAt: now, LastSuccessAt: now})
			continue
		}
		status := "success"
		if len(values) != readCount {
			status = "partial"
			statusReason = fmt.Sprintf("读取 %d 行，其中 %d 行可用于聚合", readCount, len(values))
		}
		samples = append(samples, MetricSample{
			DeviceID:   device.ID,
			MetricID:   metric.ID,
			MetricName: metric.Name,
			Value:      formatMetricFloat(metric, aggregateValues(values, metric.AggregateMethod)*metricScale(metric)),
			CreatedAt:  now,
		})
		scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: tableOID, Status: status, Reason: statusReason, ReadCount: readCount, CheckedAt: now, LastSuccessAt: now})
	}

	return samples, scans
}

func (engine Engine) collectInterfaceMetrics(ctx context.Context, device Device, client metricWalker, metrics []MetricDefinition) ([]InterfaceMetricSample, []MetricScan) {
	now := time.Now().UTC()
	samples := make([]InterfaceMetricSample, 0)
	interfaceIDs := map[int]int64{}
	scans := make([]MetricScan, 0, len(metrics))

	for _, metric := range metrics {
		tableOID := metric.TableOID
		if tableOID == "" {
			tableOID = metric.OID
		}
		type pendingRow struct {
			ifIndex int
			value   string
			info    InterfaceInfo
		}
		pending := make([]pendingRow, 0)

		walkFn := func(variable gosnmp.SnmpPDU) error {
			if variable.Type == gosnmp.NoSuchObject || variable.Type == gosnmp.NoSuchInstance || variable.Type == gosnmp.EndOfMibView {
				return nil
			}
			ifIndex, ok := interfaceIndex(tableOID, variable.Name)
			if !ok {
				return nil
			}

			value := scaledSNMPValueText(metric, variable.Value)
			info := InterfaceInfo{
				DeviceID:   device.ID,
				IfIndex:    ifIndex,
				LastSeenAt: now,
			}
			switch metric.Name {
			case "ifDescr":
				info.IfDescr = value
			case "ifOperStatus":
				info.OperStatus = value
			case "ifName":
				info.IfName, info.HasName = value, true
			case "ifAlias":
				info.IfAlias, info.HasAlias = value, true
			case "ifAdminStatus":
				info.AdminStatus = value
			case "ifSpeed", "ifHighSpeed":
				if speed, err := strconv.ParseInt(value, 10, 64); err == nil {
					if metric.Name == "ifHighSpeed" {
						speed *= 1000000
					}
					if speed >= 0 && (metric.Name == "ifHighSpeed" || speed < 4294967295) {
						info.SpeedBps = &speed
					}
				}
			}

			pending = append(pending, pendingRow{ifIndex: ifIndex, value: value, info: info})
			return nil
		}

		var upsertFailure error
		sampleCount := len(samples)
		err := client.BulkWalk(tableOID, walkFn)
		statusReason := "完整 BulkWalk 成功"
		if err != nil {
			bulkRead := len(pending)
			pending = pending[:0]
			log.Printf("bulk walk %s %s failed, fallback to walk: %v", device.Host, tableOID, err)
			if walkErr := client.Walk(tableOID, walkFn); walkErr != nil {
				scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: tableOID, Status: "failed", Reason: walkErr.Error(), ReadCount: max(bulkRead, len(pending)), CheckedAt: now})
				log.Printf("walk %s %s failed: %v", device.Host, tableOID, walkErr)
				continue
			}
			statusReason = "BulkWalk 失败，Walk 回退成功"
		}
		for _, row := range pending {
			interfaceID, ok := interfaceIDs[row.ifIndex]
			if !ok || row.info.IfDescr != "" || row.info.OperStatus != "" || row.info.HasName || row.info.HasAlias || row.info.AdminStatus != "" || row.info.SpeedBps != nil {
				var upsertErr error
				interfaceID, upsertErr = engine.Store.UpsertInterface(ctx, row.info)
				if upsertErr != nil {
					upsertFailure = upsertErr
					log.Printf("upsert interface device=%d ifIndex=%d failed: %v", device.ID, row.ifIndex, upsertErr)
					continue
				}
				interfaceIDs[row.ifIndex] = interfaceID
			}
			samples = append(samples, InterfaceMetricSample{DeviceID: device.ID, InterfaceID: interfaceID, MetricID: metric.ID, MetricName: metric.Name, IfIndex: row.ifIndex, Value: row.value, CreatedAt: now})
		}
		count := len(pending)
		status := "success"
		if count == 0 {
			status = "empty"
			statusReason = "完整查询成功但没有接口记录"
		}
		if upsertFailure != nil {
			status = "partial"
			if len(samples) == sampleCount {
				status = "failed"
			}
			statusReason = fmt.Sprintf("接口信息写入失败 %d/%d 行：%v", count-(len(samples)-sampleCount), count, upsertFailure)
		}
		scans = append(scans, MetricScan{DeviceID: device.ID, MetricID: metric.ID, Name: metric.Name, OID: tableOID, Status: status, Reason: statusReason, ReadCount: count, CheckedAt: now, LastSuccessAt: now})
	}

	return samples, scans
}

func (engine Engine) collectNeighbors(device Device, client *gosnmp.GoSNMP) []NeighborInfo {
	now := time.Now().UTC()
	neighbors := make([]NeighborInfo, 0)
	neighbors = append(neighbors, collectLLDPNeighbors(device, client, now)...)
	neighbors = append(neighbors, collectCDPNeighbors(device, client, now)...)
	return neighbors
}

func (engine Engine) evaluateAlerts(ctx context.Context, device Device, samples []MetricSample, interfaceSamples []InterfaceMetricSample) error {
	rules, err := engine.Store.ListAlertRules(ctx)
	if err != nil {
		return err
	}

	for _, rule := range rules {
		if rule.DeviceID > 0 && rule.DeviceID != device.ID {
			continue
		}
		switch rule.RuleType {
		case "cpu_threshold":
			engine.evaluateCPUAlert(ctx, device, rule, samples)
		case "interface_down":
			engine.evaluateInterfaceDownAlert(ctx, device, rule, interfaceSamples)
		}
	}
	return nil
}

func (engine Engine) evaluateCPUAlert(ctx context.Context, device Device, rule AlertRule, samples []MetricSample) {
	for _, sample := range samples {
		if rule.MetricName != "" && sample.MetricName != rule.MetricName {
			continue
		}
		if !strings.Contains(strings.ToLower(sample.MetricName), "cpu") {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(sample.Value), 64)
		if err != nil {
			continue
		}
		triggered := engine.conditionConfirmed(ctx, rule, device.ID, 0, compare(value, rule.Operator, rule.Threshold))
		title := "CPU 使用率超过阈值"
		if triggered {
			engine.upsertAlertEvent(ctx, AlertEvent{
				Rule: rule, Condition: fmt.Sprintf("%s %s %g%%", sample.MetricName, rule.Operator, rule.Threshold),
				RuleID:     rule.ID,
				DeviceID:   device.ID,
				Severity:   severity(rule.Severity),
				Title:      title,
				Message:    fmt.Sprintf("%s CPU 使用率 %.2f%%，阈值 %.2f%%", device.Name, value, rule.Threshold),
				Value:      sample.Value,
				CreatedAt:  sample.CreatedAt,
				DeviceName: device.Name,
			})
			continue
		}
		engine.resolveAlertEvent(ctx, rule.ID, device.ID, 0, title)
	}
}

func (engine Engine) evaluateInterfaceDownAlert(ctx context.Context, device Device, rule AlertRule, samples []InterfaceMetricSample) {
	adminStatus := make(map[int64]string)
	for _, sample := range samples {
		if sample.MetricName == "ifAdminStatus" {
			adminStatus[sample.InterfaceID] = strings.TrimSpace(sample.Value)
		}
	}
	for _, sample := range samples {
		if sample.MetricName != "ifOperStatus" {
			continue
		}
		if rule.InterfaceID > 0 && rule.InterfaceID != sample.InterfaceID {
			continue
		}
		title := "接口状态 Down"
		admin, known := adminStatus[sample.InterfaceID]
		if !known {
			continue
		}
		// A down operational state is actionable only when the interface is
		// administratively enabled. Unknown admin state is not enough evidence.
		adminUp := admin == "1" || strings.EqualFold(admin, "up")
		triggered := engine.conditionConfirmed(ctx, rule, device.ID, sample.InterfaceID, adminUp && (strings.TrimSpace(sample.Value) == "2" || strings.EqualFold(sample.Value, "down")))
		if triggered {
			engine.upsertAlertEvent(ctx, AlertEvent{
				Rule: rule, Condition: "ifAdminStatus = Up 且 ifOperStatus = Down",
				RuleID:      rule.ID,
				DeviceID:    device.ID,
				InterfaceID: sample.InterfaceID,
				Severity:    severity(rule.Severity),
				Title:       title,
				Message:     fmt.Sprintf("%s ifIndex %d 接口处于 Down 状态", device.Name, sample.IfIndex),
				Value:       sample.Value,
				CreatedAt:   sample.CreatedAt,
				DeviceName:  device.Name,
			})
			continue
		}
		engine.resolveAlertEvent(ctx, rule.ID, device.ID, sample.InterfaceID, title)
	}
}

type alertConditionStore interface {
	ConfirmAlertCondition(context.Context, int64, int64, int64, bool, time.Duration, time.Duration) (bool, error)
}

func (engine Engine) conditionConfirmed(ctx context.Context, rule AlertRule, deviceID, interfaceID int64, condition bool) bool {
	store, ok := engine.Store.(alertConditionStore)
	if !ok {
		return condition
	}
	maxGap := engine.Interval * 3
	if maxGap <= 0 {
		maxGap = 3 * time.Minute
	}
	confirmed, err := store.ConfirmAlertCondition(ctx, rule.ID, deviceID, interfaceID, condition, time.Duration(rule.DurationSeconds)*time.Second, maxGap)
	if err != nil {
		log.Printf("confirm alert condition rule=%d device=%d failed: %v", rule.ID, deviceID, err)
		return false
	}
	return confirmed
}

func (engine Engine) upsertAlertEvent(ctx context.Context, event AlertEvent) {
	eventID, created, err := engine.Store.UpsertAlertEvent(ctx, event)
	if err != nil {
		log.Printf("upsert alert event failed: %v", err)
		return
	}
	if created {
		event.ID = eventID
		engine.queueAlertNotifications(ctx, event, "triggered")
	}
}

func (engine Engine) resolveAlertEvent(ctx context.Context, ruleID int64, deviceID int64, interfaceID int64, title string) {
	event, err := engine.Store.ResolveAlertEvent(ctx, ruleID, deviceID, interfaceID, title)
	if err != nil {
		log.Printf("resolve alert event failed: %v", err)
		return
	}
	if event != nil {
		engine.queueAlertNotifications(ctx, *event, "resolved")
	}
}

func (engine Engine) applyHealthAlertState(ctx context.Context, device Device, status, reason string) {
	rules, err := engine.Store.ListAlertRules(ctx)
	if err != nil {
		log.Printf("list health alert rules failed: %v", err)
		return
	}
	const offlineTitle = "设备确认离线"
	const collectionTitle = "设备采集异常"
	for _, rule := range rules {
		if rule.DeviceID > 0 && rule.DeviceID != device.ID {
			continue
		}
		switch rule.RuleType {
		case "device_offline":
			if status == "offline" {
				engine.upsertAlertEvent(ctx, AlertEvent{Rule: rule, Condition: reason, RuleID: rule.ID, DeviceID: device.ID, Severity: severity(rule.Severity), Title: offlineTitle, Message: fmt.Sprintf("%s 连续探测失败，已确认不可达。%s", device.Name, reason), Value: status, CreatedAt: time.Now().UTC(), DeviceName: device.Name})
			} else if status == "collection_error" {
				engine.resolveAlertEvent(ctx, rule.ID, device.ID, 0, offlineTitle)
			}
		case "collection_error":
			if status == "collection_error" {
				engine.upsertAlertEvent(ctx, AlertEvent{Rule: rule, Condition: reason, RuleID: rule.ID, DeviceID: device.ID, Severity: severity(rule.Severity), Title: collectionTitle, Message: fmt.Sprintf("%s 的采集数据已超过 6 分钟未更新，但 SNMP 或 Ping 探测仍可达。%s", device.Name, reason), Value: status, CreatedAt: time.Now().UTC(), DeviceName: device.Name})
			} else if status == "offline" {
				engine.resolveAlertEvent(ctx, rule.ID, device.ID, 0, collectionTitle)
			}
		}
	}
}

func (engine Engine) resolveHealthIncidents(ctx context.Context, device Device) {
	if store, ok := engine.Store.(interface {
		ResetDeviceHealth(context.Context, int64) error
	}); ok {
		if err := store.ResetDeviceHealth(ctx, device.ID); err != nil {
			log.Printf("reset health state device=%d failed: %v", device.ID, err)
		}
	}
	for _, ruleType := range []string{"device_offline", "collection_error"} {
		title := "设备确认离线"
		if ruleType == "collection_error" {
			title = "设备采集异常"
		}
		for _, rule := range engine.enabledRules(ctx, ruleType, device.ID) {
			engine.resolveAlertEvent(ctx, rule.ID, device.ID, 0, title)
		}
	}
}

func (engine Engine) enabledRules(ctx context.Context, ruleType string, deviceID int64) []AlertRule {
	rules, err := engine.Store.ListAlertRules(ctx)
	if err != nil {
		log.Printf("list alert rules failed: %v", err)
		return nil
	}
	filtered := make([]AlertRule, 0)
	for _, rule := range rules {
		if rule.RuleType == ruleType && (rule.DeviceID == 0 || rule.DeviceID == deviceID) {
			filtered = append(filtered, rule)
		}
	}
	return filtered
}

func (engine Engine) queueAlertNotifications(ctx context.Context, event AlertEvent, action string) {
	if event.ID == 0 {
		return
	}
	settings := engine.Notifications
	if store, ok := engine.Store.(interface {
		LoadMailConfig(context.Context) (*mailconfig.Config, error)
	}); ok {
		config, err := store.LoadMailConfig(ctx)
		if err != nil {
			log.Printf("load email notification config failed: %v", err)
		} else if config != nil {
			settings = NotificationSettings{Enabled: config.EmailEnabled, Targets: config.EmailTo, SendResolved: config.SendResolved, SubjectPrefix: config.SubjectPrefix}
		}
	}
	record := func(channel, reason string, notifications []AlertNotification) {
		if err := engine.Store.RecordNotificationDecision(ctx, event.ID, action, channel, reason, notifications); err != nil {
			log.Printf("record %s decision for event %d failed: %v", channel, event.ID, err)
		}
	}
	if event.InterfaceID > 0 && event.Title == "接口状态 Down" {
		followed, err := engine.Store.InterfaceNotificationFollowed(ctx, event.InterfaceID)
		reason := "port_not_followed"
		if err != nil {
			log.Printf("read interface notification follow for %d: %v", event.InterfaceID, err)
			reason = "config_error"
		}
		if err != nil || !followed {
			record("email", reason, nil)
			record("wecom_app", reason, nil)
			return
		}
	}
	queue := func(channel, prefix string, enabled, sendResolved bool, targets []string) {
		reason, notifications := planAlertNotifications(event, action, channel, prefix, enabled, sendResolved, targets)
		record(channel, reason, notifications)
	}
	queue("email", settings.SubjectPrefix, settings.Enabled, settings.SendResolved, settings.Targets)
	if store, ok := engine.Store.(interface {
		LoadWeComConfig(context.Context) (*wecomconfig.Config, error)
	}); ok {
		config, err := store.LoadWeComConfig(ctx)
		if err != nil {
			log.Printf("load WeCom notification config failed: %v", err)
			record("wecom_app", "config_error", nil)
			return
		}
		if config != nil {
			queue("wecom_app", "[SNMP Monitor]", config.Enabled, config.SendResolved, []string{strings.Join(config.UserIDs, "|")})
			return
		}
	}
	record("wecom_app", "unconfigured", nil)
}

func planAlertNotifications(event AlertEvent, action, channel, prefix string, enabled, sendResolved bool, targets []string) (string, []AlertNotification) {
	if !enabled {
		return "disabled", nil
	}
	if action == "resolved" && !sendResolved {
		return "resolved_disabled", nil
	}
	var planned []AlertNotification
	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target != "" {
			planned = append(planned, AlertNotification{EventID: event.ID, Channel: channel, Target: target,
				Subject: alertNotificationSubject(prefix, event, action), Message: alertNotificationMessage(event, action)})
		}
	}
	if len(planned) == 0 {
		return "no_targets", nil
	}
	return "queued", planned
}

func alertNotificationSubject(prefix string, event AlertEvent, action string) string {
	if prefix == "" {
		prefix = "[SNMP Monitor]"
	}
	status := "Alert"
	if action == "resolved" {
		status = "Resolved"
	}
	deviceName := event.DeviceName
	if deviceName == "" {
		deviceName = fmt.Sprintf("device-%d", event.DeviceID)
	}
	return fmt.Sprintf("%s[%s][%s] %s - %s", prefix, status, event.Severity, event.Title, deviceName)
}

func alertNotificationMessage(event AlertEvent, action string) string {
	status := "告警触发"
	if action == "resolved" {
		status = "告警恢复"
	}
	lines := []string{
		fmt.Sprintf("状态: %s", status),
		fmt.Sprintf("级别: %s", event.Severity),
		fmt.Sprintf("设备: %s", event.DeviceName),
		fmt.Sprintf("标题: %s", event.Title),
		fmt.Sprintf("详情: %s", event.Message),
		fmt.Sprintf("当前值: %s", event.Value),
		fmt.Sprintf("触发时间: %s", event.CreatedAt.Format(time.RFC3339)),
	}
	if !event.ResolvedAt.IsZero() {
		lines = append(lines, fmt.Sprintf("恢复时间: %s", event.ResolvedAt.Format(time.RFC3339)))
	}
	return strings.Join(lines, "\n")
}

func compare(value float64, operator string, threshold float64) bool {
	switch operator {
	case ">=":
		return value >= threshold
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	case "=":
		return value == threshold
	default:
		return value > threshold
	}
}

func severity(value string) string {
	if value == "" {
		return "warning"
	}
	return value
}

func (engine Engine) snmpClient(device Device) *gosnmp.GoSNMP {
	client := &gosnmp.GoSNMP{
		Target:    device.Host,
		Port:      uint16(device.Port),
		Community: community(device, engine.DefaultCommunity),
		Version:   gosnmp.Version2c,
		Timeout:   engine.Timeout,
		Retries:   engine.Retries,
		MaxOids:   32,
	}
	if engine.MaxRepetitions > 0 {
		client.MaxRepetitions = engine.MaxRepetitions
	}

	if strings.TrimSpace(device.SNMPVersion) == "3" {
		client.Version = gosnmp.Version3
		client.SecurityModel = gosnmp.UserSecurityModel
		client.MsgFlags = snmpV3SecurityLevel(device.SNMPV3SecurityLevel)
		client.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName:                 device.SNMPV3Username,
			AuthenticationProtocol:   snmpV3AuthProtocol(device.SNMPV3AuthProtocol),
			AuthenticationPassphrase: device.SNMPV3AuthPassphrase,
			PrivacyProtocol:          snmpV3PrivProtocol(device.SNMPV3PrivProtocol),
			PrivacyPassphrase:        device.SNMPV3PrivPassphrase,
		}
		client.ContextName = device.SNMPV3ContextName
	}

	return client
}

func snmpV3SecurityLevel(value string) gosnmp.SnmpV3MsgFlags {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "authnopriv", "auth_no_priv":
		return gosnmp.AuthNoPriv
	case "authpriv", "auth_priv":
		return gosnmp.AuthPriv
	default:
		return gosnmp.NoAuthNoPriv
	}
}

func snmpV3AuthProtocol(value string) gosnmp.SnmpV3AuthProtocol {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "MD5":
		return gosnmp.MD5
	case "SHA", "SHA1":
		return gosnmp.SHA
	case "SHA224":
		return gosnmp.SHA224
	case "SHA256":
		return gosnmp.SHA256
	case "SHA384":
		return gosnmp.SHA384
	case "SHA512":
		return gosnmp.SHA512
	default:
		return gosnmp.NoAuth
	}
}

func snmpV3PrivProtocol(value string) gosnmp.SnmpV3PrivProtocol {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "DES":
		return gosnmp.DES
	case "AES", "AES128":
		return gosnmp.AES
	case "AES192":
		return gosnmp.AES192
	case "AES256":
		return gosnmp.AES256
	case "AES192C":
		return gosnmp.AES192C
	case "AES256C":
		return gosnmp.AES256C
	default:
		return gosnmp.NoPriv
	}
}

type lldpNeighborKey struct {
	TimeMark     string
	LocalPortNum string
	RemoteIndex  string
}

type cdpNeighborKey struct {
	IfIndex string
	Index   string
}

type lldpNeighborRow struct {
	LocalPortNum        string
	RemoteChassis       string
	RemotePortIDSubtype int
	RemotePortID        string
	RemotePortDesc      string
	RemoteSysName       string
	RemoteSysDesc       string
	RemoteMgmtAddress   string
	Raw                 map[string]string
}

type cdpNeighborRow struct {
	IfIndex        string
	RemoteAddress  string
	RemoteDeviceID string
	RemotePortID   string
	RemotePlatform string
	RemoteCaps     string
	Raw            map[string]string
}

func collectLLDPNeighbors(device Device, client *gosnmp.GoSNMP, now time.Time, scans ...*neighborScan) []NeighborInfo {
	scan := scanArgument(scans)
	localPortIDs := walkLLDPLocalPortIDs(client, scan)
	localPortDescs := walkSafeTextColumn(client, ".1.0.8802.1.1.2.1.3.7.1.4", scan)
	if len(localPortIDs) == 0 && len(localPortDescs) == 0 {
		return nil
	}

	rows := map[lldpNeighborKey]*lldpNeighborRow{}
	walkLLDPColumn := func(columnOID string, apply func(*lldpNeighborRow, interface{}, string)) {
		scan.walk(client, columnOID, func(variable gosnmp.SnmpPDU) error {
			parts := oidSuffixParts(columnOID, variable.Name)
			if len(parts) != 3 {
				return nil
			}
			key := lldpNeighborKey{TimeMark: parts[0], LocalPortNum: parts[1], RemoteIndex: parts[2]}
			row := rows[key]
			if row == nil {
				row = &lldpNeighborRow{LocalPortNum: parts[1], Raw: map[string]string{}}
				rows[key] = row
			}
			value := safeSNMPText(variable.Value)
			row.Raw[columnOID] = value
			apply(row, variable.Value, value)
			return nil
		})
	}

	walkLLDPColumn(".1.0.8802.1.1.2.1.4.1.1.5", func(row *lldpNeighborRow, raw interface{}, _ string) {
		row.RemoteChassis = topologyChassisText(raw)
	})
	walkLLDPColumn(".1.0.8802.1.1.2.1.4.1.1.6", func(row *lldpNeighborRow, _ interface{}, value string) {
		row.RemotePortIDSubtype, _ = strconv.Atoi(value)
	})
	walkLLDPColumn(".1.0.8802.1.1.2.1.4.1.1.7", func(row *lldpNeighborRow, raw interface{}, _ string) {
		row.RemotePortID = lldpIdentifierText(raw, row.RemotePortIDSubtype)
	})
	walkLLDPColumn(".1.0.8802.1.1.2.1.4.1.1.8", func(row *lldpNeighborRow, _ interface{}, value string) { row.RemotePortDesc = value })
	walkLLDPColumn(".1.0.8802.1.1.2.1.4.1.1.9", func(row *lldpNeighborRow, _ interface{}, value string) { row.RemoteSysName = value })
	walkLLDPColumn(".1.0.8802.1.1.2.1.4.1.1.10", func(row *lldpNeighborRow, _ interface{}, value string) { row.RemoteSysDesc = value })

	scan.walk(client, ".1.0.8802.1.1.2.1.4.2.1.3", func(variable gosnmp.SnmpPDU) error {
		parts := oidSuffixParts(".1.0.8802.1.1.2.1.4.2.1.3", variable.Name)
		if len(parts) >= 5 {
			key := lldpNeighborKey{TimeMark: parts[0], LocalPortNum: parts[1], RemoteIndex: parts[2]}
			if row := rows[key]; row != nil {
				row.RemoteMgmtAddress = lldpManagementAddress(parts)
			}
		}
		return nil
	})
	neighbors := make([]NeighborInfo, 0, len(rows))
	for _, row := range rows {
		if row.RemoteChassis == "" && row.RemotePortID == "" && row.RemoteSysName == "" {
			continue
		}
		localPortID := localPortIDs[row.LocalPortNum]
		localPortDesc := localPortDescs[row.LocalPortNum]
		neighbors = append(neighbors, NeighborInfo{
			DeviceID:          device.ID,
			LocalPortID:       localPortID,
			LocalPortDescr:    localPortDesc,
			Protocol:          "lldp",
			RemoteChassisID:   topologyChassisText(row.RemoteChassis),
			RemoteDeviceName:  firstNonEmpty(row.RemoteSysName, topologyChassisText(row.RemoteChassis)),
			RemoteMgmtAddress: row.RemoteMgmtAddress,
			RemotePortID:      row.RemotePortID,
			RemotePortDescr:   row.RemotePortDesc,
			RemoteSysName:     row.RemoteSysName,
			RemoteSysDescr:    row.RemoteSysDesc,
			Raw:               row.Raw,
			LastSeenAt:        now,
		})
	}
	return neighbors
}

func collectCDPNeighbors(device Device, client *gosnmp.GoSNMP, now time.Time, scans ...*neighborScan) []NeighborInfo {
	scan := scanArgument(scans)
	rows := map[cdpNeighborKey]*cdpNeighborRow{}
	walkCDPColumn := func(columnOID string, apply func(*cdpNeighborRow, string)) {
		scan.walk(client, columnOID, func(variable gosnmp.SnmpPDU) error {
			parts := oidSuffixParts(columnOID, variable.Name)
			if len(parts) < 2 {
				return nil
			}
			key := cdpNeighborKey{IfIndex: parts[0], Index: parts[1]}
			row := rows[key]
			if row == nil {
				row = &cdpNeighborRow{IfIndex: parts[0], Raw: map[string]string{}}
				rows[key] = row
			}
			value := snmpValueText(variable.Value)
			row.Raw[columnOID] = value
			apply(row, value)
			return nil
		})
	}

	walkCDPColumn(".1.3.6.1.4.1.9.9.23.1.2.1.1.4", func(row *cdpNeighborRow, value string) { row.RemoteAddress = value })
	walkCDPColumn(".1.3.6.1.4.1.9.9.23.1.2.1.1.6", func(row *cdpNeighborRow, value string) { row.RemoteDeviceID = value })
	walkCDPColumn(".1.3.6.1.4.1.9.9.23.1.2.1.1.7", func(row *cdpNeighborRow, value string) { row.RemotePortID = value })
	walkCDPColumn(".1.3.6.1.4.1.9.9.23.1.2.1.1.8", func(row *cdpNeighborRow, value string) { row.RemotePlatform = value })
	walkCDPColumn(".1.3.6.1.4.1.9.9.23.1.2.1.1.9", func(row *cdpNeighborRow, value string) { row.RemoteCaps = value })

	neighbors := make([]NeighborInfo, 0, len(rows))
	for _, row := range rows {
		if row.RemoteDeviceID == "" && row.RemotePortID == "" {
			continue
		}
		ifIndex, _ := strconv.Atoi(row.IfIndex)
		neighbors = append(neighbors, NeighborInfo{
			DeviceID:          device.ID,
			LocalIfIndex:      ifIndex,
			Protocol:          "cdp",
			RemoteChassisID:   row.RemoteDeviceID,
			RemoteDeviceName:  row.RemoteDeviceID,
			RemotePortID:      row.RemotePortID,
			RemotePortDescr:   row.RemotePortID,
			RemoteMgmtAddress: normalizeIPv4Text(row.RemoteAddress),
			RemoteSysName:     row.RemoteDeviceID,
			RemoteSysDescr:    row.RemotePlatform,
			Raw:               row.Raw,
			LastSeenAt:        now,
		})
	}
	return neighbors
}

func walkTextColumn(client *gosnmp.GoSNMP, columnOID string, scans ...*neighborScan) map[string]string {
	scan := scanArgument(scans)
	values := map[string]string{}
	scan.walk(client, columnOID, func(variable gosnmp.SnmpPDU) error {
		parts := oidSuffixParts(columnOID, variable.Name)
		if len(parts) != 1 {
			return nil
		}
		values[parts[0]] = snmpValueText(variable.Value)
		return nil
	})
	return values
}

func walkSafeTextColumn(client *gosnmp.GoSNMP, columnOID string, scans ...*neighborScan) map[string]string {
	scan := scanArgument(scans)
	values := map[string]string{}
	scan.walk(client, columnOID, func(variable gosnmp.SnmpPDU) error {
		parts := oidSuffixParts(columnOID, variable.Name)
		if len(parts) != 1 {
			return nil
		}
		values[parts[0]] = safeSNMPText(variable.Value)
		return nil
	})
	return values
}

func walkLLDPLocalPortIDs(client *gosnmp.GoSNMP, scan *neighborScan) map[string]string {
	const subtypeOID = ".1.0.8802.1.1.2.1.3.7.1.2"
	const portIDOID = ".1.0.8802.1.1.2.1.3.7.1.3"
	subtypes := map[string]int{}
	scan.walk(client, subtypeOID, func(variable gosnmp.SnmpPDU) error {
		parts := oidSuffixParts(subtypeOID, variable.Name)
		if len(parts) != 1 {
			return nil
		}
		subtypes[parts[0]], _ = strconv.Atoi(snmpValueText(variable.Value))
		return nil
	})
	values := map[string]string{}
	scan.walk(client, portIDOID, func(variable gosnmp.SnmpPDU) error {
		parts := oidSuffixParts(portIDOID, variable.Name)
		if len(parts) != 1 {
			return nil
		}
		values[parts[0]] = lldpIdentifierText(variable.Value, subtypes[parts[0]])
		return nil
	})
	return values
}

// safeSNMPText makes arbitrary SNMP OCTET STRING values safe for PostgreSQL
// text columns and JSON. Keep printable UTF-8 intact; represent binary values
// as an explicit hex string so no information is lost.
func safeSNMPText(value interface{}) string {
	text := snmpValueText(value)
	if !utf8.ValidString(text) || strings.ContainsRune(text, '\x00') {
		return "hex:" + hex.EncodeToString([]byte(text))
	}
	return text
}

func lldpIdentifierText(value interface{}, subtype int) string {
	data, ok := value.([]byte)
	if !ok {
		return safeSNMPText(value)
	}
	switch subtype {
	case 3: // lldpPortIdSubtype: macAddress
		if len(data) == 6 || len(data) == 8 {
			return net.HardwareAddr(data).String()
		}
	case 4: // lldpPortIdSubtype: networkAddress
		if len(data) == 5 && data[0] == 1 {
			return net.IP(data[1:]).String()
		}
		if len(data) == 17 && data[0] == 2 {
			return net.IP(data[1:]).String()
		}
	}
	return safeSNMPText(data)
}

func walkColumn(client *gosnmp.GoSNMP, columnOID string, walkFn func(gosnmp.SnmpPDU) error) error {
	var values []gosnmp.SnmpPDU
	collect := func(v gosnmp.SnmpPDU) error { values = append(values, v); return nil }
	if err := client.BulkWalk(columnOID, collect); err != nil {
		values = nil
		if err := client.Walk(columnOID, collect); err != nil {
			return err
		}
	}
	for _, value := range values {
		if err := walkFn(value); err != nil {
			return err
		}
	}
	return nil
}

func oidSuffixParts(baseOID string, variableOID string) []string {
	suffix := strings.TrimPrefix(oidKey(variableOID), oidKey(baseOID))
	suffix = strings.TrimPrefix(suffix, ".")
	if suffix == "" {
		return nil
	}
	return strings.Split(suffix, ".")
}

func normalizeIPv4Text(value string) string {
	value = strings.TrimSpace(value)
	parts := strings.Split(value, ".")
	if len(parts) < 4 {
		return ""
	}
	last := parts[len(parts)-4:]
	for _, part := range last {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 || number > 255 {
			return ""
		}
	}
	return strings.Join(last, ".")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func interfaceIndex(tableOID string, variableOID string) (int, bool) {
	suffix := strings.TrimPrefix(oidKey(variableOID), oidKey(tableOID))
	suffix = strings.TrimPrefix(suffix, ".")
	if suffix == "" || strings.Contains(suffix, ".") {
		return 0, false
	}
	index, err := strconv.Atoi(suffix)
	return index, err == nil
}

func oidKey(oid string) string {
	return strings.TrimLeft(oid, ".")
}

func snmpValueText(value interface{}) string {
	switch typed := value.(type) {
	case []byte:
		return string(typed)
	case string:
		return typed
	case nil:
		return ""
	default:
		if bigint := gosnmp.ToBigInt(value); bigint != nil {
			return bigint.String()
		}
		return fmt.Sprint(typed)
	}
}

func snmpNumericValue(value interface{}) (float64, bool) {
	text := strings.TrimSpace(snmpValueText(value))
	if text == "" {
		return 0, false
	}
	number, err := strconv.ParseFloat(text, 64)
	return number, err == nil
}

func scaledSNMPValueText(metric MetricDefinition, value interface{}) string {
	if metric.ValueType == "string" || (metricScale(metric) == 1 && (metric.ValueType == "counter" || strings.HasPrefix(metric.Name, "ifHC"))) {
		return snmpValueText(value)
	}
	number, ok := snmpNumericValue(value)
	if !ok {
		return snmpValueText(value)
	}
	return formatMetricFloat(metric, number*metricScale(metric))
}

func metricScale(metric MetricDefinition) float64 {
	if metric.Scale == 0 {
		return 1
	}
	return metric.Scale
}

func aggregateValues(values []float64, method string) float64 {
	if len(values) == 0 {
		return 0
	}

	switch strings.ToLower(strings.TrimSpace(method)) {
	case "avg", "average":
		var total float64
		for _, value := range values {
			total += value
		}
		return total / float64(len(values))
	case "sum":
		var total float64
		for _, value := range values {
			total += value
		}
		return total
	case "first":
		return values[0]
	case "latest", "last":
		return values[len(values)-1]
	default:
		maximum := values[0]
		for _, value := range values[1:] {
			if value > maximum {
				maximum = value
			}
		}
		return maximum
	}
}

func formatFloat(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func formatMetricFloat(metric MetricDefinition, value float64) string {
	precision := metric.Precision
	if precision < 0 {
		precision = 2
	}
	if precision == 0 {
		return strconv.FormatInt(int64(math.Round(value)), 10)
	}
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', precision, 64)
}

func community(device Device, fallback string) string {
	if device.Community != "" {
		return device.Community
	}
	return fallback
}
