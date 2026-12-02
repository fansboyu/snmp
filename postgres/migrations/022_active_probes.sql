create table probe_agents (
  id text primary key,
  heartbeat_at timestamptz not null
);

create table probe_targets (
  id bigserial primary key,
  name text not null,
  kind text not null check (kind in ('http','icmp')),
  target text not null,
  agent_id text not null default 'local',
  interval_seconds int not null check (interval_seconds between 30 and 86400),
  timeout_seconds int not null check (timeout_seconds between 2 and 20),
  expected_status int not null default 200 check (expected_status between 100 and 599),
  enabled boolean not null default true,
  due_at timestamptz not null default now(),
  consecutive_failures int not null default 0,
  consecutive_successes int not null default 0,
  active_event_id bigint references alert_events(id) on delete set null
);

create table probe_results (
  id bigserial primary key,
  target_id bigint not null references probe_targets(id) on delete cascade,
  agent_id text not null,
  checked_at timestamptz not null default now(),
  status text not null check (status in ('success','failed','probe_error')),
  duration_ms double precision not null,
  reason text not null default '',
  details jsonb not null
);
create index probe_results_target_time on probe_results(target_id,checked_at desc,id desc);
create index probe_results_retention on probe_results(checked_at);
create index probe_targets_due on probe_targets(agent_id,due_at) where enabled;
