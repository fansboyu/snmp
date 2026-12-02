create table wireless_controllers (
  device_id bigint primary key references devices(id) on delete cascade,
  enabled boolean not null default true,
  checked_at timestamptz,
  last_success_at timestamptz,
  scan_status text,
  scan_reason text
);

create table wireless_aps (
  id bigserial primary key,
  controller_id bigint not null references wireless_controllers(device_id) on delete cascade,
  mac text not null,
  name text,
  management_ip inet,
  operation_state integer,
  clients integer check (clients >= 0),
  observed_at timestamptz not null,
  missing boolean not null default false,
  interface_id bigint references device_interfaces(id) on delete set null,
  unique (controller_id, mac)
);

create index wireless_aps_mac on wireless_aps(mac);
create index wireless_aps_bound_interface on wireless_aps(interface_id) where interface_id is not null;
