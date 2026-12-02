alter table device_interfaces add column if not exists notification_followed boolean not null default false;
