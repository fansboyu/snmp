package collector

import "time"

type Device struct {
	ID                   int64
	Name                 string
	Host                 string
	Port                 int
	Community            string
	SNMPVersion          string
	SNMPV3Username       string
	SNMPV3SecurityLevel  string
	SNMPV3AuthProtocol   string
	SNMPV3AuthPassphrase string
	SNMPV3PrivProtocol   string
	SNMPV3PrivPassphrase string
	SNMPV3ContextName    string
	TemplateID           int64
	UpdatedAt            time.Time
}

type MetricDefinition struct {
	ID              int64
	Name            string
	OID             string
	Unit            string
	DisplayName     string
	Description     string
	MetricKind      string
	TableOID        string
	ValueType       string
	Scale           float64
	Precision       int
	AggregateMethod string
	DisplayGroup    string
	Vendor          string
	Chartable       bool
	Alertable       bool
}

type MetricSample struct {
	DeviceID   int64
	MetricID   int64
	MetricName string
	Value      string
	CreatedAt  time.Time
}

type MetricScan struct {
	DeviceID          int64
	MetricID          int64
	Name              string
	OID               string
	Status            string
	Reason            string
	ReadCount         int
	SavedCount        int
	LastValidSampleAt time.Time
	CheckedAt         time.Time
	LastSuccessAt     time.Time
}

type InterfaceInfo struct {
	AdminStatus string
	SpeedBps    *int64
	HasName     bool
	HasAlias    bool
	DeviceID    int64
	IfIndex     int
	IfDescr     string
	IfName      string
	IfAlias     string
	OperStatus  string
	LastSeenAt  time.Time
}

type InterfaceMetricSample struct {
	DeviceID    int64
	InterfaceID int64
	MetricID    int64
	MetricName  string
	IfIndex     int
	Value       string
	CreatedAt   time.Time
}

type NeighborInfo struct {
	DeviceID          int64
	LocalIfIndex      int
	LocalPortID       string
	LocalPortDescr    string
	Protocol          string
	RemoteChassisID   string
	RemoteDeviceName  string
	RemotePortID      string
	RemotePortDescr   string
	RemoteMgmtAddress string
	RemoteSysName     string
	RemoteSysDescr    string
	Raw               map[string]string
	LastSeenAt        time.Time
}

type AlertRule struct {
	ID              int64
	Name            string
	RuleType        string
	Severity        string
	DeviceID        int64
	InterfaceID     int64
	MetricName      string
	Operator        string
	Threshold       float64
	DurationSeconds int
	Enabled         bool
}

type AlertEvent struct {
	Rule        AlertRule
	Condition   string
	ID          int64
	RuleID      int64
	DeviceID    int64
	InterfaceID int64
	Severity    string
	Title       string
	Message     string
	Value       string
	CreatedAt   time.Time
	ResolvedAt  time.Time
	Status      string
	DeviceName  string
}

type RetentionPolicy struct {
	MetricSamplesDays        int
	InterfaceSamplesDays     int
	RollupSamplesDays        int
	ResolvedAlertsDays       int
	AlertNotificationsDays   int
	DiscoveryHistoryDays     int
	EndpointObservationsDays int
	BatchSize                int
}

func (policy RetentionPolicy) Enabled() bool {
	return policy.MetricSamplesDays > 0 ||
		policy.InterfaceSamplesDays > 0 ||
		policy.RollupSamplesDays > 0 ||
		policy.ResolvedAlertsDays > 0 ||
		policy.AlertNotificationsDays > 0 ||
		policy.DiscoveryHistoryDays > 0 ||
		policy.EndpointObservationsDays > 0
}

type CleanupStats struct {
	MetricSamples        int64
	InterfaceSamples     int64
	RollupSamples        int64
	ResolvedAlerts       int64
	AlertNotifications   int64
	DiscoveryJobs        int64
	EndpointObservations int64
}

type RollupPolicy struct {
	Enabled        bool
	Interval       time.Duration
	BucketSeconds  int
	LookbackWindow time.Duration
}

func (policy RollupPolicy) Runnable() bool {
	return policy.Enabled && policy.Interval > 0 && policy.BucketSeconds > 0 && policy.LookbackWindow > 0
}

type RollupStats struct {
	MetricSamples    int64
	InterfaceSamples int64
}

type AlertNotification struct {
	ID         int64
	EventID    int64
	Channel    string
	Target     string
	Status     string
	Subject    string
	Message    string
	Error      string
	RetryCount int
	CreatedAt  time.Time
	SentAt     time.Time
}

type NotificationSettings struct {
	Enabled       bool
	Targets       []string
	SendResolved  bool
	SubjectPrefix string
}
