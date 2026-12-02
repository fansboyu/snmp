package database

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"snmp-monitor/collector-go/internal/collector"
)

func (store *PostgresStore) WirelessControllerIDs(ctx context.Context) (map[int64]bool, error) {
	rows, err := store.pool.Query(ctx, "select device_id from wireless_controllers where enabled")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func (store *PostgresStore) SaveWirelessSnapshot(ctx context.Context, id int64, at time.Time, snapshot collector.WirelessSnapshot) error {
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var lockedID int64
	err = tx.QueryRow(ctx, `update wireless_controllers set checked_at=$2, scan_status=$3, scan_reason=$4,
		last_success_at=case when $3='success' then $2 else last_success_at end
		where device_id=$1 and enabled and (checked_at is null or checked_at < $2)
		returning device_id`, id, at, snapshot.Status, snapshot.Reason).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	if len(snapshot.APs) > 0 {
		batch := &pgx.Batch{}
		for _, ap := range snapshot.APs {
			batch.Queue(`insert into wireless_aps(controller_id,mac,name,management_ip,operation_state,clients,observed_at)
			values($1,$2,nullif($3,''),nullif($4,'')::inet,$5,$6,$7)
			on conflict(controller_id,mac) do update set name=coalesce(excluded.name,wireless_aps.name),
			  management_ip=coalesce(excluded.management_ip,wireless_aps.management_ip),
			  operation_state=excluded.operation_state,clients=excluded.clients,observed_at=excluded.observed_at,missing=false`,
				id, ap.MAC, ap.Name, ap.ManagementIP, ap.OperationState, ap.Clients, at)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
	}
	if snapshot.Status == "success" {
		if _, err := tx.Exec(ctx, "update wireless_aps set missing=true where controller_id=$1 and observed_at<$2 and not missing", id, at); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
