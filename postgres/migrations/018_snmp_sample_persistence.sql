-- Older scan rows recorded reads only. Their persistence outcome is unknown.
alter table snmp_metric_scans
  add column if not exists read_count integer check (read_count >= 0),
  add column if not exists saved_count integer check (saved_count >= 0),
  add column if not exists last_valid_sample_at timestamptz;

alter table snmp_metric_scans drop constraint if exists snmp_metric_scans_status_check;
alter table snmp_metric_scans add constraint snmp_metric_scans_status_check
  check (status in ('success','partial','empty','unsupported','failed'));
