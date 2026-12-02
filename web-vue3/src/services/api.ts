export interface Device {
  id: string
  name: string
  host: string
  port: number
  group_id?: string | null
  group_name?: string | null
  community?: string | null
  snmp_version: '2c' | '3'
  snmp_v3_username?: string | null
  snmp_v3_security_level?: 'noAuthNoPriv' | 'authNoPriv' | 'authPriv'
  snmp_v3_auth_protocol?: string | null
  snmp_v3_auth_passphrase?: string | null
  snmp_v3_priv_protocol?: string | null
  snmp_v3_priv_passphrase?: string | null
  snmp_v3_context_name?: string | null
  enabled: boolean
  online_status?: 'online' | 'offline' | 'checking' | 'collection_error' | 'unknown' | 'pending' | 'disabled'
  last_probe_at?: string | null
  probe_reason?: string | null
  consecutive_failures?: number
  last_seen_at?: string | null
  created_at?: string
}

export interface MetricDefinition {
  id: string
  name: string
  oid: string
  unit: string
  display_name?: string | null
  description?: string | null
  metric_kind: 'scalar' | 'interface' | 'walk'
  table_oid?: string | null
  value_type?: 'gauge' | 'counter' | 'status' | 'string' | 'timeticks' | string
  scale?: string | number
  precision?: number
  aggregate_method?: 'latest' | 'max' | 'avg' | 'sum' | 'first' | string
  display_group?: string | null
  vendor?: string | null
  chartable?: boolean
  alertable?: boolean
  enabled: boolean
  sort_order?: number
  binding_enabled?: boolean
  required?: boolean
}

export interface DeviceGroup {
  id: string
  name: string
  description?: string | null
  template_id?: string | null
  template_name?: string | null
  device_count?: number
}

export interface OidTemplate {
  id: string
  name: string
  description?: string | null
  vendor?: string | null
  device_type?: string | null
  enabled: boolean
  definition_count?: number
}

export interface MetricSample {
  created_at: string
  device_name: string
  metric_name: string
  unit: string
  value_text: string
}

export interface HealthStatus {
  status: string
  databaseTime: string
}

export interface AuthUser {
  username: string
  displayName: string
}

export interface LoginResponse {
  token: string
  user: AuthUser
}

export interface CreateDevicePayload {
  name: string
  host: string
  port?: number
  group_id?: string | null
  community?: string
  snmp_version?: '2c' | '3'
  snmp_v3_username?: string | null
  snmp_v3_security_level?: 'noAuthNoPriv' | 'authNoPriv' | 'authPriv'
  snmp_v3_auth_protocol?: string | null
  snmp_v3_auth_passphrase?: string | null
  snmp_v3_priv_protocol?: string | null
  snmp_v3_priv_passphrase?: string | null
  snmp_v3_context_name?: string | null
  enabled?: boolean
}

export interface DeviceInterface {
  notification_followed?: boolean
  oper_status_sampled_at?: string | null
  error_counters?: {name:string;value:string;sampled_at:string}[]
  device_host?: string
  admin_status?: string | null
  speed_bps?: string | number | null
  user_note?: string
  traffic_summary?: PortTrafficSummary
  id: string
  device_id: string
  device_name: string
  group_id?: string | null
  group_name?: string | null
  if_index: number
  if_descr?: string | null
  if_name?: string | null
  if_alias?: string | null
  oper_status?: string | null
  last_seen_at?: string
}

export function setPortNotificationFollow(id: string, followed: boolean): Promise<{notification_followed: boolean}> {
  return request(`/api/interfaces/${encodeURIComponent(id)}/notification-follow`, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ followed })
  })
}

export interface SnmpMetricScan {
  metric_id: string
  metric_name: string
  status: string
  reason: string
  read_count: number | null
  saved_count: number | null
  last_valid_sample_at: string | null
}

export function listSnmpMetricScans(deviceId: string): Promise<SnmpMetricScan[]> {
  return request(`/api/metrics/snmp-status?deviceId=${encodeURIComponent(deviceId)}`)
}

export interface InterfaceMetricSample {
  created_at: string
  device_id: string
  device_name: string
  interface_id: string
  if_index: number
  interface_name: string
  metric_name: string
  unit: string
  value_text: string
}

export interface ChartPoint {
  time: string
  value?: number | null
  count?: number
  in_bps?: number | null
  out_bps?: number | null
}

export interface PortTrafficSummary {
  in_bps: number | null
  out_bps: number | null
  in_utilization: number | null
  out_utilization: number | null
  sampled_at: string | null
  sample_interval_seconds: number | null
  data_status: 'no_data' | 'stale' | 'invalid' | 'partial' | 'fresh'
  in_quality: string
  out_quality: string
  counter_bits: number
}
export interface PortTrafficPoint extends ChartPoint {
  in_utilization: number | null
  out_utilization: number | null
  in_quality: string
  out_quality: string
}
export interface PortTrafficResult {
  counter_scans?: Array<{metric_name: string; status: string; reason: string; checked_at: string}>
  summary: PortTrafficSummary
  points: PortTrafficPoint[]
  stats: { in: { average_bps: number | null; peak_bps: number | null; coverage_seconds: number; sample_count: number }; out: { average_bps: number | null; peak_bps: number | null; coverage_seconds: number; sample_count: number } }
  start: string
  end: string
  resolution: string
}
export interface InterfaceEndpoint {
  vlan_id: number | null
  mac_address: string
  if_index: number
  mac_seen_at: string
  ip_address: string | null
  ip_vlan_id: number | null
  ip_source_device_id?: string | null
  ip_source_device_name?: string | null
  ip_source_if_index?: number | null
  ip_seen_at?: string | null
  confidence: 'high' | 'medium' | 'ambiguous' | 'mac_only'
  match_state: 'matched' | 'candidate' | 'ambiguous' | 'mac_only'
  mac_location_count: number
  ip_source_count: number
}
export interface InterfaceEndpointScan {
  protocol: string
  status: string
  reason: string
  checked_at: string
  last_success_at?: string | null
  neighbor_count: number
}
export interface InterfaceEndpointResult {
  wireless_aps?: Array<{ id: string; name: string | null; mac: string; controller_id: string; controller_name: string }>
  interface_id: string
  device_id: string
  if_index: number
  items: InterfaceEndpoint[]
  scans: InterfaceEndpointScan[]
  port_evidence: {neighbor_count:number;mac_count:number;likely_uplink:boolean}
  observed_at: string | null
}

export interface WirelessInventory {
  enabled: boolean
  device_enabled: boolean
  scan_status: string | null
  scan_reason: string | null
  checked_at: string | null
  last_success_at: string | null
  aps: Array<{
    id: string
    mac: string
    name: string | null
    management_ip: string | null
    state: string
    clients: number | null
    observed_at: string
    candidates: Array<{
      device_id: string; interface_id: string; device_name: string; interface_name: string
      sources: string[]; observed_at: string | null
    }>
  }>
}

export interface ProbeResult {
  id: string
  checked_at: string
  status: string
  reason: string
  duration_ms: number
  details: {status_code?: number; sent?: number; received?: number; loss_percent?: number; avg_rtt_ms?: number}
}
export interface ProbeTarget {
  id: string
  name: string
  kind: 'http' | 'icmp'
  target: string
  agent_id: string
  enabled: boolean
  status: string
  checked_at: string | null
  reason: string | null
}
export interface ProbeConfig {
  name: string; kind: 'http' | 'icmp'; target: string
  interval_seconds: number; timeout_seconds: number; expected_status: number
}
const probeAction = (path: string, method: string, body?: object) => request('/api/probes' + path, {
  method, ...(body ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {})
})
export const listProbes = () => request<ProbeTarget[]>('/api/probes')
export const listProbeResults = (id: string) => request<ProbeResult[]>(`/api/probes/${id}/results`)
export const createProbe = (config: ProbeConfig) => probeAction('', 'POST', config)
export const enableProbe = (id: string, enabled: boolean) => probeAction(`/${id}`, 'PATCH', {enabled})
export const enqueueProbe = (id: string) => probeAction(`/${id}/run`, 'POST')

export const getWirelessInventory = (id: string): Promise<WirelessInventory> =>
  request(`/api/wireless/controllers/${encodeURIComponent(id)}/aps`)
export const setWirelessController = (id: string, enabled: boolean): Promise<unknown> =>
  request(`/api/wireless/controllers/${encodeURIComponent(id)}`, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled })
  })
export const bindWirelessPort = (id: string, interfaceId: string | null): Promise<unknown> =>
  request(`/api/wireless/aps/${encodeURIComponent(id)}/port`, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ interface_id: interfaceId })
  })
export function getPort(id: string, deviceId: string, signal?: AbortSignal): Promise<DeviceInterface> {
  return request(`/api/interfaces/${id}${querySuffix({deviceId})}`,{signal})
}
export function getPortEndpoints(id: string, deviceId: string, signal?: AbortSignal): Promise<InterfaceEndpointResult> {
  return request(`/api/interfaces/${id}/endpoints${querySuffix({deviceId})}`,{signal})
}
export function getPortTraffic(id: string, params: Record<string,string>, signal?: AbortSignal): Promise<PortTrafficResult> {
  return request(`/api/interfaces/${id}/traffic${querySuffix(params)}`,{signal})
}
export function getPortSummary(id: string, deviceId: string, signal?: AbortSignal): Promise<PortTrafficSummary> {
  return request(`/api/interfaces/${id}/traffic-summary${querySuffix({deviceId})}`,{signal})
}
export function savePortNote(id: string, note: string): Promise<DeviceInterface> {
  return request(`/api/interfaces/${id}/note`,{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify({user_note:note})})
}

export interface InterfaceStatusPoint {
  status: 'up' | 'down' | 'unknown'
  count: number
}

export interface AlertSummary {
  active_count: number
  resolved_count: number
  critical_count: number
  warning_count: number
}

export interface AlertRule {
  id: string
  name: string
  rule_type: string
  severity: 'warning' | 'critical' | 'info'
  device_id?: string | null
  device_name?: string | null
  interface_id?: string | null
  interface_name?: string | null
  metric_name?: string | null
  operator?: string | null
  threshold?: string | number | null
  duration_seconds: number
  enabled: boolean
  created_at?: string
  updated_at?: string
}

export interface AlertEvent {
  id: string
  rule_id?: string | null
  rule_name?: string | null
  device_id?: string | null
  device_name?: string | null
  interface_id?: string | null
  interface_name?: string | null
  severity: 'warning' | 'critical' | 'info'
  status: 'active' | 'resolved'
  title: string
  message?: string | null
  value_text?: string | null
  triggered_at: string
  last_seen_at: string
  resolved_at?: string | null
  resolution_source?: string
}

export interface AlertNotification {
  id: string
  event_id: string
  event_title?: string | null
  severity?: 'warning' | 'critical' | 'info'
  event_status?: 'active' | 'resolved'
  device_name?: string | null
  channel: string
  target?: string | null
  status: 'pending' | 'sending' | 'sent' | 'failed'
  subject?: string | null
  message?: string | null
  error?: string | null
  retry_count: number
  created_at: string
  sent_at?: string | null
  updated_at?: string
}

export interface TestEmailResponse {
  event: AlertEvent
  notifications: AlertNotification[]
}

export interface EmailNotificationConfig {
  emailEnabled: boolean
  emailTo: string[]
  sendResolved: boolean
  subjectPrefix: string
  smtpHost: string
  smtpPort: number
  smtpFrom: string
  smtpUsername: string
  smtpTlsMode: 'starttls' | 'implicit' | 'none'
  smtpPasswordConfigured: boolean
  emailToConfigured: boolean
  source: 'database' | 'environment'
}

export interface WeComNotificationConfig {
  enabled: boolean
  corpId: string
  agentId: number
  userIds: string[]
  sendResolved: boolean
  secretConfigured: boolean
  source: 'database'
}

export async function getEmailNotificationConfig(): Promise<EmailNotificationConfig> {
  return request('/api/alerts/notification-config')
}

export async function saveEmailNotificationConfig(payload: Omit<EmailNotificationConfig, 'source' | 'smtpPasswordConfigured' | 'emailToConfigured'> & { smtpPassword?: string; clearPassword?: boolean }): Promise<EmailNotificationConfig> {
  return request('/api/alerts/notification-config', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export interface DiscoveryJob {
  id: string
  cidr: string
  port: number
  snmp_version: '2c'
  community?: string
  timeout_ms: number
  retries: number
  concurrency: number
  status: 'pending' | 'running' | 'completed' | 'failed' | 'canceled'
  total_hosts: number
  scanned_hosts: number
  discovered_hosts: number
  error_message?: string | null
  started_at?: string | null
  finished_at?: string | null
  created_at: string
  updated_at: string
}

export interface DiscoveryResult {
  id: string
  job_id: string
  host: string
  port: number
  snmp_version: '2c'
  sys_name?: string | null
  sys_descr?: string | null
  sys_object_id?: string | null
  recommended_template_id?: string | null
  recommended_template_name?: string | null
  response_ms?: number | null
  status: 'discovered' | 'imported'
  device_id?: string | null
  device_name?: string | null
  error_message?: string | null
  discovered_at: string
  imported_at?: string | null
}

export interface TopologyMap {
  root_node_id?:string|null
  id: string
  name: string
  description?: string | null
  is_default: boolean
  created_at?: string
  updated_at?: string
}

export interface TopologyNode {
  asset_kind?:string
  asset_vendor?:string
  asset_model?:string
  display_kind?:string
  asset_source?:string
  interface_summary?:{total:number;up:number;down:number;fresh:boolean}
  endpoint_summary?:TopologyEndpointSummary
  position_locked?: boolean
  layer?: 'core' | 'aggregation' | 'access' | 'external'
  identity_key?: string | null
  device_status?: Device['online_status']
  last_sample_at?: string | null
  probe_reason?: string | null
  id: string
  map_id: string
  device_id?: string | null
  device_name?: string | null
  device_host?: string | null
  device_enabled?: boolean | null
  group_name?: string | null
  label: string
  node_type: 'device' | 'network' | 'custom'
  x: string | number
  y: string | number
  width: string | number
  height: string | number
  created_at?: string
  updated_at?: string
}

export interface TopologyEndpointSummary {
  data_status: 'fresh'|'empty'|'stale'|'failed'|'unsupported'|'not_collected'
  mac_count: number
  terminal_count: number
  ip_count: number
  known_uplink_mac_count: number
  shared_port_mac_count: number
  observed_at: string | null
  checked_at: string | null
  fdb_protocol: string | null
}

export interface TopologyEndpointItem {
  row_key: string
  vlan_id: number | null
  mac_address: string
  if_index: number
  interface_name: string
  interface_alias: string | null
  ip_address: string | null
  ip_vlan_id: number | null
  ip_source_device_id: string | null
  ip_source_device_name: string | null
  ip_seen_at: string | null
  endpoint_kind: 'terminal_estimate'|'network_link'|'shared_port'
  exclusion_reason: string
  ip_match_state: 'mac_only'|'unique_candidate'|'ambiguous'
  observed_at: string
}

export interface TopologyNodeEndpoints {
  wireless_aps?: Array<{id: string; name: string | null; mac: string; interface_id: string; interface_name: string}>
  device_id: string | null
  device_name: string | null
  summary: TopologyEndpointSummary
  items: TopologyEndpointItem[]
  scans: Array<{protocol:string;status:string;reason:string;checked_at:string;last_success_at?:string|null}>
}

export interface TopologyLink {
  lifecycle?:'current'|'history'
  retired_at?:string|null
  retired_reason?:string
  id: string
  map_id: string
  source_node_id: string
  target_node_id: string
  source_interface_id?: string | null
  source_interface_name?: string | null
  target_interface_id?: string | null
  target_interface_name?: string | null
  label?: string | null
  link_type: 'manual' | 'lldp' | 'cdp'
  status: 'unknown' | 'up' | 'down' | 'stale' | 'unconfirmed' | 'disabled' | 'degraded'
  reason?: string
  physical_key?: string | null
  evidence_ids?: string[]
  protocols?: string[]
  binding_locked?: boolean
  bundle_id?: string | null
  confirmation?: string
  evidence_count?: number
  discovery_protocol?: string | null
  neighbor_id?: string | null
  auto_discovered?: boolean
  last_seen_at?: string | null
  created_at?: string
  updated_at?: string
}

export interface TopologyData {
  tree?:{parent:Record<string,string|null>;parent_link:Record<string,string>;depth:Record<string,number>;roots:string[];order:string[]}
  discovery?: TopologyDiscovery
  devices?: Array<Pick<Device, 'id' | 'name' | 'host' | 'enabled' | 'group_id' | 'group_name' | 'online_status'>>
  ports?: DeviceInterface[]
  neighbors?: DeviceNeighbor[]
  scans?: Array<{device_id:string; device_name:string; protocol:string; status:string; reason:string; checked_at:string; last_success_at?:string; neighbor_count:number}>
  map: TopologyMap
  nodes: TopologyNode[]
  links: TopologyLink[]
}

export interface DeviceNeighbor {
  match_state?: 'matched' | 'conflict' | 'unmatched' | 'needs_confirmation'
  match_basis?: string
  binding_locked?: boolean
  candidates?: Array<{id:string;name:string}>
  id: string
  device_id: string
  device_name: string
  device_host: string
  local_interface_id?: string | null
  local_interface_name?: string | null
  local_if_index?: number | null
  local_port_id?: string | null
  local_port_descr?: string | null
  protocol: 'lldp' | 'cdp'
  remote_chassis_id?: string | null
  remote_device_name?: string | null
  remote_port_id?: string | null
  remote_port_descr?: string | null
  remote_mgmt_address?: string | null
  remote_sys_name?: string | null
  remote_sys_descr?: string | null
  remote_device_id?: string | null
  remote_device_name_matched?: string | null
  remote_interface_id?: string | null
  remote_interface_name?: string | null
  first_seen_at: string
  last_seen_at: string
  stale: boolean
}

export interface TopologyScanRequest {
  id:string; device_id:string; status:'pending'|'running'|'completed'|'failed';reason:string;
  created_at:string;started_at?:string;finished_at?:string
}
export interface TopologyDiscovery {
  summary:{total:number;attempted:number;successful:number;pending:number;evidence:number;unmatched:number;unmapped_ports:number;links:number;conflicts:number;needs_confirmation:number;single_sided_links:number;stale_evidence:number}
  devices:Array<{id:string;name:string;host:string;enabled:boolean;status:string;checked_at:string|null;request?:TopologyScanRequest;
    scans:Array<{protocol:string;status:string;reason:string;checked_at:string;neighbor_count:number}>;
    endpoint_scans:Array<{protocol:string;status:string;reason:string;checked_at:string;neighbor_count:number}>}>
}
export const requestTopologyScan = (id:string):Promise<TopologyScanRequest> => request(`/api/topology/devices/${id}/scan`,{method:'POST'})

export interface AutoSyncTopologyResponse {
  created_nodes: number
  updated_links: number
  topology: TopologyData
}

export interface CreateDiscoveryJobPayload {
  cidr: string
  port: number
  community: string
  timeout_ms: number
  retries: number
  concurrency: number
}

export interface ImportDiscoveryResultsPayload {
  resultIds: string[]
  group_id?: string | null
  enabled?: boolean
}

export interface ImportDiscoveryResultsResponse {
  imported: Device[]
  skipped: Array<{ resultId: string; reason: string; deviceId?: string }>
}

export async function getHealth(): Promise<HealthStatus> {
  return request('/health')
}

export async function login(username: string, password: string): Promise<LoginResponse> {
  return request('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password })
  })
}

export async function getCurrentUser(): Promise<{ user: AuthUser }> {
  return request('/api/auth/me')
}

export async function changePassword(currentPassword: string, newPassword: string): Promise<{ user: AuthUser }> {
  return request('/api/auth/password', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ currentPassword, newPassword })
  })
}

export async function listDevices(): Promise<Device[]> {
  return request('/api/devices')
}

export async function createDevice(payload: CreateDevicePayload): Promise<Device> {
  return request('/api/devices', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function updateDevice(id: string, payload: Partial<CreateDevicePayload>): Promise<Device> {
  return request(`/api/devices/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function deleteDevice(id: string): Promise<Device> {
  return request(`/api/devices/${id}`, {
    method: 'DELETE'
  })
}

export async function listDeviceGroups(): Promise<DeviceGroup[]> {
  return request('/api/device-groups')
}

export async function createDeviceGroup(payload: Pick<DeviceGroup, 'name' | 'description' | 'template_id'>): Promise<DeviceGroup> {
  return request('/api/device-groups', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function updateDeviceGroup(id: string, payload: Partial<Pick<DeviceGroup, 'name' | 'description' | 'template_id'>>): Promise<DeviceGroup> {
  return request(`/api/device-groups/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function listMetricDefinitions(): Promise<MetricDefinition[]> {
  return request('/api/metrics/definitions')
}

export async function listOidTemplates(): Promise<OidTemplate[]> {
  return request('/api/metrics/templates')
}

export async function createOidTemplate(payload: Pick<OidTemplate, 'name' | 'description' | 'vendor' | 'device_type' | 'enabled'>): Promise<OidTemplate> {
  return request('/api/metrics/templates', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function listTemplateDefinitions(templateId: string): Promise<MetricDefinition[]> {
  return request(`/api/metrics/templates/${templateId}/definitions`)
}

export async function addTemplateDefinition(templateId: string, metricId: string, sortOrder = 0): Promise<unknown> {
  return request(`/api/metrics/templates/${templateId}/definitions`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ metric_id: metricId, sort_order: sortOrder })
  })
}

export async function updateTemplateDefinition(
  templateId: string,
  metricId: string,
  payload: Partial<Pick<MetricDefinition, 'sort_order' | 'binding_enabled' | 'required'>>
): Promise<unknown> {
  const body = {
    sort_order: payload.sort_order,
    enabled: payload.binding_enabled,
    required: payload.required
  }
  return request(`/api/metrics/templates/${templateId}/definitions/${metricId}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  })
}

export async function listMetricSamples(params: Record<string, string | number> = {}): Promise<MetricSample[]> {
  const query = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => query.set(key, String(value)))
  const suffix = query.toString() ? `?${query.toString()}` : ''
  return request(`/api/metrics/samples${suffix}`)
}

export async function listInterfaces(params: Record<string, string | number> = {}): Promise<DeviceInterface[]> {
  return request(`/api/interfaces${querySuffix(params)}`)
}

export async function listInterfaceSamples(params: Record<string, string | number> = {}): Promise<InterfaceMetricSample[]> {
  return request(`/api/interfaces/samples${querySuffix(params)}`)
}

export async function getCpuChart(params: Record<string, string | number> = {}): Promise<ChartPoint[]> {
  return request(`/api/charts/cpu${querySuffix(params)}`)
}

export async function getMemoryChart(params: Record<string, string | number> = {}): Promise<ChartPoint[]> {
  return request(`/api/charts/memory${querySuffix(params)}`)
}

export async function getInterfaceTrafficChart(params: Record<string, string | number> = {}): Promise<ChartPoint[]> {
  return request(`/api/charts/interface-traffic${querySuffix(params)}`)
}

export async function getInterfaceStatusChart(params: Record<string, string | number> = {}): Promise<InterfaceStatusPoint[]> {
  return request(`/api/charts/interface-status${querySuffix(params)}`)
}

export async function getCollectionTrendChart(params: Record<string, string | number> = {}): Promise<ChartPoint[]> {
  return request(`/api/charts/collection-trend${querySuffix(params)}`)
}

export async function getAlertSummary(): Promise<AlertSummary> {
  return request('/api/alerts/summary')
}

export async function listAlertRules(): Promise<AlertRule[]> {
  return request('/api/alerts/rules')
}

export async function createAlertRule(payload: Partial<AlertRule>): Promise<AlertRule> {
  return request('/api/alerts/rules', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function updateAlertRule(id: string, payload: Partial<AlertRule>): Promise<AlertRule> {
  return request(`/api/alerts/rules/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export interface AlertExplanation {
  trigger_evidence: Record<string, unknown> | null
  value_text: string | null
  resolution_source: string | null
  decisions: Array<{event_phase: string; channel: string; reason: string}>
  deliveries: Array<{event_phase: string | null; channel: string; target: string; status: string; retry_count: number; error: string | null; sent_at: string | null}>
}

export function getAlertExplanation(id: string): Promise<AlertExplanation> {
  return request(`/api/alerts/events/${encodeURIComponent(id)}/explanation`)
}

export async function listAlertEvents(params: Record<string, string | number> = {}): Promise<AlertEvent[]> {
  return request(`/api/alerts/events${querySuffix(params)}`)
}

export async function resolveAlertEvent(id: string): Promise<AlertEvent> {
  return request(`/api/alerts/events/${id}/resolve`, {
    method: 'PATCH'
  })
}

export async function listAlertNotifications(params: Record<string, string | number> = {}): Promise<AlertNotification[]> {
  return request(`/api/alerts/notifications${querySuffix(params)}`)
}

export async function retryAlertNotification(id: string): Promise<AlertNotification> {
  return request(`/api/alerts/notifications/${id}/retry`, {
    method: 'PATCH'
  })
}

export async function sendTestEmail(): Promise<TestEmailResponse> {
  return request('/api/alerts/notifications/test-email', {
    method: 'POST'
  })
}

export async function getWeComNotificationConfig(): Promise<WeComNotificationConfig> {
  return request('/api/alerts/wecom-config')
}

export async function saveWeComNotificationConfig(payload: Omit<WeComNotificationConfig, 'source' | 'secretConfigured'> & { appSecret?: string; clearSecret?: boolean }): Promise<WeComNotificationConfig> {
  return request('/api/alerts/wecom-config', {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
  })
}

export async function sendTestWeComNotification(): Promise<TestEmailResponse> {
  return request('/api/alerts/notifications/test-wecom', { method: 'POST' })
}

export async function createDiscoveryJob(payload: CreateDiscoveryJobPayload): Promise<DiscoveryJob> {
  return request('/api/discovery/jobs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function listDiscoveryJobs(params: Record<string, string | number> = {}): Promise<DiscoveryJob[]> {
  return request(`/api/discovery/jobs${querySuffix(params)}`)
}

export async function getDiscoveryJob(id: string): Promise<DiscoveryJob> {
  return request(`/api/discovery/jobs/${id}`)
}

export async function cancelDiscoveryJob(id: string): Promise<DiscoveryJob> {
  return request(`/api/discovery/jobs/${id}/cancel`, {
    method: 'PATCH'
  })
}

export async function listDiscoveryResults(jobId: string, params: Record<string, string | number> = {}): Promise<DiscoveryResult[]> {
  return request(`/api/discovery/jobs/${jobId}/results${querySuffix(params)}`)
}

export async function importDiscoveryResults(payload: ImportDiscoveryResultsPayload): Promise<ImportDiscoveryResultsResponse> {
  return request('/api/discovery/results/import', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function getDefaultTopology(): Promise<TopologyData> {
  return request('/api/topology/default')
}

export async function listTopologyNeighbors(params: Record<string, string | number> = {}): Promise<DeviceNeighbor[]> {
  return request(`/api/topology/neighbors${querySuffix(params)}`)
}

export async function syncAutoTopology(): Promise<AutoSyncTopologyResponse> {
  return request('/api/topology/default/auto-sync', {
    method: 'POST'
  })
}

export async function createTopologyNode(payload: Partial<TopologyNode>): Promise<TopologyNode> {
  return request('/api/topology/default/nodes', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function getTopologyNodeEndpoints(nodeId: string, signal?: AbortSignal): Promise<TopologyNodeEndpoints> {
  return request(`/api/topology/default/nodes/${nodeId}/endpoints`, { signal })
}

export async function updateTopologyNode(id: string, payload: Partial<TopologyNode>): Promise<TopologyNode> {
  return request(`/api/topology/nodes/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function deleteTopologyNode(id: string): Promise<{ id: string }> {
  return request(`/api/topology/nodes/${id}`, {
    method: 'DELETE'
  })
}

export async function createTopologyLink(payload: Partial<TopologyLink>): Promise<TopologyLink> {
  return request('/api/topology/default/links', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function updateTopologyLink(id: string, payload: Partial<TopologyLink>): Promise<TopologyLink> {
  return request(`/api/topology/links/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  })
}

export async function deleteTopologyLink(id: string): Promise<{ id: string }> {
  return request(`/api/topology/links/${id}`, {
    method: 'DELETE'
  })
}

export async function saveTopologyLayout(nodes: Array<{ id: string; x: number; y: number; width?: number; height?: number }>): Promise<TopologyData> {
  return request('/api/topology/default/layout', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ nodes })
  })
}

function querySuffix(params: Record<string, string | number>): string {
  const query = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => query.set(key, String(value)))
  return query.toString() ? `?${query.toString()}` : ''
}

export const authTokenKey = 'snmp-monitor-token'

export function getAuthToken(): string {
  return localStorage.getItem(authTokenKey) || ''
}

export function setAuthToken(token: string): void {
  localStorage.setItem(authTokenKey, token)
}

export function clearAuthToken(): void {
  localStorage.removeItem(authTokenKey)
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const headers = new Headers(options?.headers)
  const token = getAuthToken()
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`)
  }

  const response = await fetch(path, {
    ...options,
    headers
  })
  if (!response.ok) {
    if (response.status === 401) {
      clearAuthToken()
    }
    const error = await response.json().catch(() => null)
    if (error?.message) {
      throw new Error(error.message)
    }
    throw new Error(`请求失败：${response.status}`)
  }
  return response.json() as Promise<T>
}

export interface TopologyDetail {
  link: TopologyLink
  nodes: TopologyNode[]
  traffic: Array<PortTrafficResult & {port:DeviceInterface}>
  alerts: Array<Pick<AlertEvent,'id'|'title'|'status'|'severity'|'last_seen_at'>>
  evidence: DeviceNeighbor[]
  members: TopologyLink[]
}
export interface TopologyChange {id:string;entity_type:string;entity_id:string;action:string;created_at:string;before_data:Record<string,unknown>|null;after_data:Record<string,unknown>|null}
export interface TopologyFlow {id:string;source:PortTrafficSummary|null;target:PortTrafficSummary|null}
export interface SyslogStatus {
  online: boolean
  started_at: string | null
  updated_at: string | null
  last_received_at: string | null
  received_count: string
  stored_count: string
  dropped_count: string
  last_error: string | null
  host_port: number | null
  last_hour_count: number
  critical_count: number
  error_count: number
  warning_count: number
}
export interface SyslogEvent {
  id: string
  received_at: string
  reported_at: string | null
  source_ip: string
  hostname: string | null
  device_id: string | null
  device_name: string | null
  facility: number | null
  severity: number | null
  app_name: string | null
  procid: string | null
  msgid: string | null
  structured_data: string | null
  syslog_version: number | null
  parsed: boolean
  message: string
  raw_message: string
}
export interface SyslogEventPage {
  items: SyslogEvent[]
  total: number
  page: number
  pageSize: number
  start: string
  end: string
}
export interface SyslogEventQuery {
  q?: string
  deviceId?: string
  severity?: string
  range?: string
  start?: string
  end?: string
  page?: number
  pageSize?: number
}

export interface ConfigBackupProfile {
  device_id?: string
  protocol: 'ssh' | 'netconf'
  platform: 'cisco_ios' | 'huawei_vrp' | 'h3c_comware'
  port: number
  username: string
  auth_mode?: 'password' | 'private_key'
  host_key_fingerprint: string
  enabled: boolean
  interval_hours: number
  retention_count: number
  last_backup_at?: string | null
  credential_configured: boolean
}
export interface ConfigBackupRow {
  device_id: string
  device_name: string
  host: string
  enabled: boolean
  protocol?: string | null
  platform?: string | null
  interval_hours?: number | null
  retention_count?: number | null
  credential_configured: boolean
  last_backup_at?: string | null
  latest_version_id?: string | null
  latest_version_at?: string | null
  latest_sha256?: string | null
  latest_changed?: boolean | null
  latest_size_bytes?: number | null
  latest_job_id?: string | null
  latest_job_status?: 'queued' | 'running' | 'succeeded' | 'failed' | null
  latest_job_trigger?: 'manual' | 'scheduled' | null
  latest_job_requested_at?: string | null
  latest_job_finished_at?: string | null
  latest_job_error?: string | null
  latest_job_attempts?: number | null
}
export interface ConfigBackupVersion {
  id: string
  device_id: string
  created_at: string
  sha256: string
  size_bytes: number
  baseline: boolean
  changed: boolean
  previous_version_id: string | null
  trigger_type: string
  status: string
}
export interface ConfigBackupDiff {
  baseline: boolean
  changed: boolean
  details_available: boolean
  added: string[]
  removed: string[]
  previous_created_at?: string
  message?: string
}

const jsonRequest = (method: string, payload: unknown): RequestInit => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) })
export const getConfigBackupOverview = (): Promise<{items: ConfigBackupRow[]}> => request('/api/config-backups')
export const getConfigBackupProfile = (deviceId: string): Promise<ConfigBackupProfile> => request(`/api/config-backups/devices/${deviceId}/profile`)
export const saveConfigBackupProfile = (deviceId: string, payload: Record<string, unknown>): Promise<ConfigBackupProfile> => request(`/api/config-backups/devices/${deviceId}/profile`, jsonRequest('PUT', payload))
export const requestConfigBackup = (deviceId: string): Promise<{id: string; status: string}> => request(`/api/config-backups/devices/${deviceId}/run`, { method: 'POST' })
export const getConfigBackupVersions = (deviceId: string): Promise<{items: ConfigBackupVersion[]}> => request(`/api/config-backups/devices/${deviceId}/versions`)
export const getConfigBackupJobs = (): Promise<{items: Array<Record<string, unknown>>}> => request('/api/config-backups/jobs')
export const getConfigBackupDiff = (versionId: string): Promise<ConfigBackupDiff> => request(`/api/config-backups/versions/${versionId}/diff`)
export async function downloadConfigBackup(versionId: string): Promise<Blob> {
  const headers = new Headers()
  const token = getAuthToken()
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const response = await fetch(`/api/config-backups/versions/${versionId}/download`, { headers })
  if (!response.ok) {
    const error = await response.json().catch(() => null)
    throw new Error(error?.message || `请求失败：${response.status}`)
  }
  return response.blob()
}

export const getSyslogStatus = (): Promise<SyslogStatus> => request('/api/syslog/status')
export const getSyslogEvents = (params: SyslogEventQuery): Promise<SyslogEventPage> => {
  const query = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== '') query.set(key, String(value))
  })
  return request(`/api/syslog/events?${query.toString()}`)
}
export const getTopologyHistory = (before?:string):Promise<TopologyChange[]> => request(`/api/topology/default/history${before?`?before=${before}`:''}`)
export const getTopologyLayoutPreview = ():Promise<TopologyNode[]> => request('/api/topology/default/layout-preview')
export const setTopologyRoot = (id:string|null):Promise<TopologyMap> => request('/api/topology/default/settings',{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify({root_node_id:id})})
export const setTopologyLifecycle = (id:string,lifecycle:'current'|'history'):Promise<TopologyLink> => request(`/api/topology/links/${id}/lifecycle`,{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify({lifecycle})})
export const getTopologyDetail = (id:string,range='1h',signal?:AbortSignal):Promise<TopologyDetail> => request(`/api/topology/links/${id}/detail?range=${range}`,{signal})
export const getTopologyTraffic = (ids:string[],signal?:AbortSignal):Promise<TopologyFlow[]> => request('/api/topology/default/traffic',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({link_ids:ids}),signal})
export const setTopologyNode = (id:string,payload:Partial<TopologyNode>):Promise<TopologyNode> => request(`/api/topology/nodes/${id}/settings`,{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload)})
export const setTopologyLink = (id:string,payload:Partial<TopologyLink>):Promise<TopologyLink> => request(`/api/topology/links/${id}/settings`,{method:'PATCH',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload)})
export const bindTopologyNeighbor = (id:string,remote_device_id:string,remote_interface_id?:string):Promise<AutoSyncTopologyResponse> => request(`/api/topology/neighbors/${id}/binding`,{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({remote_device_id,remote_interface_id:remote_interface_id||null})})
