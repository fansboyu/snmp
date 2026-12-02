package probe

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const agent = "local"

func Serve(ctx context.Context, db *pgxpool.Pool, executor Executor) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var heartbeat, cleanup time.Time
	for ctx.Err() == nil {
		if time.Now().After(heartbeat) {
			hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := db.Exec(hctx, `insert into probe_agents values($1,now()) on conflict(id) do update set heartbeat_at=now()`, agent)
			cancel()
			if err != nil {
				log.Printf("probe heartbeat: %v", err)
			}
			heartbeat = time.Now().Add(10 * time.Second)
		}
		if time.Now().After(cleanup) {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := db.Exec(cctx, `delete from probe_results where id in
			  (select id from probe_results where checked_at<now()-interval '30 days' order by checked_at limit 5000)`)
			cancel()
			if err != nil {
				log.Printf("probe retention: %v", err)
			}
			cleanup = time.Now().Add(time.Minute)
		}
		if err := runNext(ctx, db, executor); err != nil && ctx.Err() == nil {
			log.Printf("probe job: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// The row lock is scoped to a single bounded run, allowing concurrent workers
// to skip a task while the result, state and notification commit together.
func runNext(parent context.Context, db *pgxpool.Pool, executor Executor) error {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var t Target
	var failures, successes int
	var event *int64
	err = tx.QueryRow(ctx, `select id,name,kind,target,interval_seconds,timeout_seconds,expected_status,
	  consecutive_failures,consecutive_successes,active_event_id from probe_targets
	  where enabled and agent_id=$1 and due_at<=now() order by due_at,id limit 1 for update skip locked`, agent).
		Scan(&t.ID, &t.Name, &t.Kind, &t.Address, &t.Interval, &t.Timeout, &t.ExpectedStatus, &failures, &successes, &event)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	r := executor.Run(ctx, t)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, err = tx.Exec(ctx, `insert into probe_results(target_id,agent_id,status,duration_ms,reason,details,checked_at)
	  values($1,$2,$3,$4,$5,$6,clock_timestamp())`, t.ID, agent, r.Status, r.Duration, r.Reason, r.Details); err != nil {
		return err
	}
	if event != nil {
		var active bool
		if err = tx.QueryRow(ctx, "select status='active' from alert_events where id=$1", event).Scan(&active); err != nil {
			return err
		}
		if !active {
			event = nil
			failures = 0
			successes = 0
		}
	}
	if r.Status == "failed" {
		failures = min(3, failures+1)
		successes = 0
	} else if r.Status == "success" {
		successes = min(2, successes+1)
		failures = 0
	} else {
		failures = 0
		successes = 0
	}
	title := fmt.Sprintf("拨测失败 · %s (#%d)", t.Name, t.ID)
	if failures == 3 && event == nil {
		var id int64
		err = tx.QueryRow(ctx, `insert into alert_events(severity,status,title,message,value_text,trigger_evidence)
		  values('warning','active',$1,$2,$3,jsonb_build_object('condition','连续 3 次拨测失败','message',$2::text,'probe_id',$4::text))
		  returning id`, title, r.Reason, r.Status, agent).Scan(&id)
		if err != nil {
			return err
		}
		event = &id
		if err = enqueue(ctx, tx, id, "triggered", title, r.Reason); err != nil {
			return err
		}
	} else if event != nil && successes == 2 {
		cmd, err := tx.Exec(ctx, `update alert_events set status='resolved',resolved_at=now(),last_seen_at=now()
		  where id=$1 and status='active'`, event)
		if err != nil {
			return err
		}
		if cmd.RowsAffected() > 0 {
			if err = enqueue(ctx, tx, *event, "resolved", title, "连续两次拨测成功"); err != nil {
				return err
			}
		}
		event = nil
	}
	_, err = tx.Exec(ctx, `update probe_targets set consecutive_failures=$2,consecutive_successes=$3,
	  active_event_id=$4,due_at=clock_timestamp()+make_interval(secs=>$5) where id=$1`, t.ID, failures, successes, event, float64(t.Interval))
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func enqueue(ctx context.Context, tx pgx.Tx, event int64, phase, title, message string) error {
	subject := title
	if phase == "resolved" {
		subject = "已恢复 · " + title
	}
	_, err := tx.Exec(ctx, `
	  with channels as (
	    select 'email' as channel,config->>'emailEnabled'='true' as enabled,
	      config->>'sendResolved'='true' as recovery,
	      coalesce(config->'emailTo','[]'::jsonb) as targets
	    from email_notification_config where id=1
	    union all
	    select 'wecom_app',config->>'enabled'='true',config->>'sendResolved'='true',
	      jsonb_build_array((select string_agg(value,'|') from jsonb_array_elements_text(coalesce(config->'userIds','[]'::jsonb))))
	    from wecom_app_notification_config where id=1
	  ), eligible as (
	    select channel, target from channels cross join lateral jsonb_array_elements_text(targets) target
	    where enabled and ($2='triggered' or recovery) and nullif(trim(target),'') is not null
	  ), delivered as (
	    insert into alert_notifications(event_id,event_phase,channel,target,status,subject,message,next_retry_at,updated_at)
	    select $1,$2,channel,target,'pending',$3,$4,now(),now() from eligible
	    on conflict(event_id,channel,target,subject) do nothing returning channel
	  )
	  insert into alert_notification_decisions(event_id,event_phase,channel,reason)
	  select $1,$2,c.channel,case when not coalesce(x.enabled,false) then 'disabled'
	    when $2='resolved' and not coalesce(x.recovery,false) then 'resolved_disabled'
	    when exists(select 1 from eligible e where e.channel=c.channel) then 'queued' else 'no_targets' end
	  from (values ('email'),('wecom_app')) c(channel) left join channels x using(channel)
	  on conflict do nothing`, event, phase, subject, message)
	return err
}
