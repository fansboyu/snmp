alter table alert_events add column if not exists trigger_evidence jsonb;
alter table alert_notifications add column if not exists event_phase text;
create table if not exists alert_notification_decisions (
  event_id bigint not null references alert_events(id) on delete cascade,
  event_phase text not null,
  channel text not null,
  reason text not null,
  primary key (event_id, event_phase, channel)
);
