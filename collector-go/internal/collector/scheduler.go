package collector

import (
	"context"
	"log"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type scheduledDevice struct {
	device                 Device
	fastDue, neighborDue   time.Time
	busy, enabled, healthy bool
	attempted              bool
	requestID              int64
	failures               int
	revision               uint64
	cancel                 context.CancelFunc
}

type collectionJob struct {
	device    Device
	neighbors bool
	revision  uint64
	ctx       context.Context
	requestID int64
}

type collectionResult struct {
	job     collectionJob
	success bool
}

func positiveDuration(value, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return value
}

// Advance the original schedule, skipping missed slots instead of replaying them.
func nextSlot(due, now time.Time, interval time.Duration) time.Time {
	if due.After(now) {
		return due
	}
	return due.Add((now.Sub(due)/interval + 1) * interval)
}

func failureDelay(interval time.Duration, failures int) time.Duration {
	if failures > 3 {
		failures = 3
	}
	return interval * time.Duration(1<<failures)
}

func (engine *Engine) Run(ctx context.Context) error {
	engine.Interval = positiveDuration(engine.Interval, time.Minute)
	engine.DeviceTimeout = positiveDuration(engine.DeviceTimeout, 45*time.Second)
	engine.NeighborInterval = positiveDuration(engine.NeighborInterval, 10*time.Minute)
	engine.NeighborTimeout = positiveDuration(engine.NeighborTimeout, 15*time.Second)
	engine.RefreshInterval = positiveDuration(engine.RefreshInterval, 5*time.Second)
	engine.DatabaseTimeout = positiveDuration(engine.DatabaseTimeout, 10*time.Second)
	engine.MaintenanceTimeout = positiveDuration(engine.MaintenanceTimeout, 2*time.Minute)
	if engine.WorkerCount <= 0 {
		engine.WorkerCount = 16
	}
	log.Printf("scheduler started: workers=%d interval=%s device_budget=%s neighbors=%s neighbor_budget=%s", engine.WorkerCount, engine.Interval, engine.DeviceTimeout, engine.NeighborInterval, engine.NeighborTimeout)
	if store, ok := engine.Store.(wirelessStore); ok {
		wirelessCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			engine.runWireless(wirelessCtx, store)
		}()
		defer func() { cancel(); <-done }()
	}
	return engine.runScheduler(ctx, engine.runCollectionJob)
}

func (engine *Engine) runScheduler(ctx context.Context, execute func(collectionJob) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var workers sync.WaitGroup
	jobs := make(chan collectionJob) // No unbounded queue; overdue work remains in device state.
	results := make(chan collectionResult, engine.WorkerCount)
	catalog := make(chan []Device, 1)
	requests := make(chan []TopologyRequest, 1)
	var protected atomic.Bool
	protected.Store(engine.StorageGuard.Path != "")
	workers.Add(2)
	go func() { defer workers.Done(); engine.refreshDevices(ctx, catalog) }()
	go func() { defer workers.Done(); engine.runMaintenance(ctx, &protected) }()
	if store, ok := engine.Store.(TopologyRequestStore); ok {
		workers.Add(1)
		go func() { defer workers.Done(); engine.refreshTopologyRequests(ctx, store, requests) }()
	}
	if store, ok := engine.Store.(HealthStore); ok {
		workers.Add(1)
		go func() { defer workers.Done(); engine.runHealthChecks(ctx, store) }()
	}
	for n := 0; n < engine.WorkerCount; n++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job := <-jobs:
					success := execute(job)
					select {
					case results <- collectionResult{job, success}:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	defer workers.Wait()
	// Cancel before joining workers, including when the parent context is canceled.
	defer cancel()
	states := make(map[int64]*scheduledDevice)
	ticker := time.NewTicker(min(engine.RefreshInterval, 100*time.Millisecond))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case devices := <-catalog:
			now := time.Now()
			for _, state := range states {
				state.enabled = false
			}
			for _, device := range devices {
				state := states[device.ID]
				if state == nil {
					// Stable offsets avoid synchronized full-fleet bursts after restart.
					offset := time.Duration(uint64(device.ID)*2654435761%1000) * engine.Interval / 1000
					state = &scheduledDevice{device: device, fastDue: now.Add(offset), neighborDue: now, revision: 1}
					states[device.ID] = state
				} else if state.device != device {
					if state.cancel != nil {
						state.cancel()
					}
					state.device, state.fastDue, state.neighborDue = device, now, now
					state.revision++
					state.failures = 0
					state.healthy = false
					state.attempted = false
				}
				state.enabled = true
			}
			for id, state := range states {
				if !state.enabled {
					if state.cancel != nil {
						state.cancel()
					}
					if !state.busy {
						delete(states, id)
					}
				}
			}
		case pending := <-requests:
			for _, request := range pending {
				if state := states[request.DeviceID]; state != nil && state.requestID == 0 {
					state.requestID = request.ID
				}
			}
		case result := <-results:
			state := states[result.job.device.ID]
			if state == nil {
				continue
			}
			state.busy = false
			state.cancel()
			state.cancel = nil
			if result.job.requestID != 0 && state.requestID == result.job.requestID {
				state.requestID = 0
			}
			if !state.enabled {
				delete(states, result.job.device.ID)
				continue
			}
			if state.revision != result.job.revision {
				continue
			}
			if !result.job.neighbors {
				state.attempted = true
				state.healthy = result.success
				if result.success {
					state.failures = 0
				} else {
					state.failures++
					state.fastDue = time.Now().Add(failureDelay(engine.Interval, state.failures))
				}
			}
		case <-ticker.C:
		}
		if protected.Load() {
			continue
		}
		now := time.Now()
		ready := make([]*scheduledDevice, 0, len(states))
		for _, state := range states {
			if state.enabled && !state.busy {
				ready = append(ready, state)
			}
		}
		sort.Slice(ready, func(i, j int) bool { return ready[i].fastDue.Before(ready[j].fastDue) })
		// Explicit requests get priority; then fast jobs precede periodic neighbors.
		for _, phase := range []int{0, 1, 2} {
			for _, state := range ready {
				if state.busy {
					continue
				}
				neighbors := phase != 1
				if phase == 0 && state.requestID == 0 || phase != 0 && state.requestID != 0 {
					continue
				}
				due, budget := state.fastDue, engine.DeviceTimeout
				if neighbors {
					if phase != 0 && (!state.attempted || !state.fastDue.After(now)) {
						continue
					}
					due, budget = state.neighborDue, engine.NeighborTimeout
					if phase == 0 {
						due = now
					}
				}
				if due.After(now) {
					continue
				}
				jobCtx, stop := context.WithTimeout(ctx, budget)
				job := collectionJob{device: state.device, neighbors: neighbors, revision: state.revision, ctx: jobCtx, requestID: state.requestID}
				select {
				case jobs <- job:
					state.busy, state.cancel = true, stop
					if neighbors {
						state.neighborDue = nextSlot(due, now, engine.NeighborInterval)
					} else {
						state.fastDue = nextSlot(due, now, engine.Interval)
					}
				default:
					stop()
				}
			}
		}
	}
}

func (engine *Engine) refreshDevices(ctx context.Context, catalog chan<- []Device) {
	ticker := time.NewTicker(engine.RefreshInterval)
	defer ticker.Stop()
	for {
		readCtx, cancel := context.WithTimeout(ctx, engine.DatabaseTimeout)
		devices, err := engine.Store.ListEnabledDevices(readCtx)
		cancel()
		if err != nil {
			log.Printf("refresh devices failed: %v", err)
		} else {
			select {
			case catalog <- devices:
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// One owner for StorageGuard and all maintenance: no competing cleanup runs.
func (engine *Engine) runMaintenance(ctx context.Context, protected *atomic.Bool) {
	ticker := time.NewTicker(engine.RefreshInterval)
	defer ticker.Stop()
	var cleanupDue, rollupDue time.Time
	for {
		guardCtx, cancel := context.WithTimeout(ctx, engine.MaintenanceTimeout)
		decision := engine.StorageGuard.Evaluate(guardCtx, engine.Store)
		cancel()
		protected.Store(decision.Protected)
		now := time.Now()
		if engine.RollupPolicy.Runnable() && !rollupDue.After(now) {
			workCtx, stop := context.WithTimeout(ctx, engine.MaintenanceTimeout)
			engine.rollupSamples(workCtx)
			stop()
			rollupDue = nextSlot(now, time.Now(), engine.RollupPolicy.Interval)
		}
		if engine.CleanupInterval > 0 && engine.RetentionPolicy.Enabled() && !cleanupDue.After(now) {
			workCtx, stop := context.WithTimeout(ctx, engine.MaintenanceTimeout)
			engine.cleanupOldData(workCtx)
			stop()
			cleanupDue = nextSlot(now, time.Now(), engine.CleanupInterval)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func (engine *Engine) runCollectionJob(job collectionJob) bool {
	started := time.Now()
	success := false
	defer func() {
		log.Printf("collection finished: device=%d neighbors=%t success=%t elapsed=%s", job.device.ID, job.neighbors, success, time.Since(started).Round(time.Millisecond))
	}()
	if err := job.ctx.Err(); err != nil {
		return false
	}
	if job.neighbors {
		requestStatus, requestReason := "failed", "邻居采集未完成，请检查 SNMP 连通性和采集日志"
		if job.requestID != 0 {
			store, ok := engine.Store.(TopologyRequestStore)
			if !ok {
				return false
			}
			claimed, err := store.ClaimTopologyRequest(job.ctx, job.requestID)
			if err != nil || !claimed {
				return false
			}
			defer func() {
				finishCtx, cancel := context.WithTimeout(context.Background(), engine.DatabaseTimeout)
				defer cancel()
				if err := store.FinishTopologyRequest(finishCtx, job.requestID, requestStatus, requestReason); err != nil {
					log.Printf("finish topology request=%d: %v", job.requestID, err)
				}
			}()
		}
		client := engine.snmpClient(job.device)
		networkCtx, stop := context.WithTimeout(job.ctx, engine.NeighborTimeout-min(3*time.Second, engine.NeighborTimeout/5))
		defer stop()
		client.Context = networkCtx
		if err := client.Connect(); err != nil {
			return false
		}
		defer client.Conn.Close()
		snapshot := engine.collectTopologySnapshot(job.device, client)
		if job.ctx.Err() != nil {
			return false
		}
		if store, ok := engine.Store.(TopologyStore); ok {
			success = store.SaveTopologySnapshot(job.ctx, job.device.ID, snapshot) == nil
		} else {
			complete := true
			for _, scan := range snapshot.Scans {
				if scan.Status != "success" && scan.Status != "empty" {
					complete = false
				}
			}
			success = complete && engine.Store.SaveNeighbors(job.ctx, job.device.ID, snapshot.Neighbors) == nil
		}
		if success {
			requestStatus, requestReason = "completed", "采集已完成，请查看各协议结果；不支持或无邻居不代表断线"
			for _, scan := range snapshot.Scans {
				if scan.Status == "failed" || scan.Status == "partial" {
					requestStatus, requestReason = "failed", "部分或全部协议查询失败，请查看协议详情后重试"
					break
				}
			}
		}
		return success
	}
	metrics, err := engine.Store.ListMetrics(job.ctx, job.device.TemplateID)
	if err != nil {
		log.Printf("list metrics for device=%d failed: %v", job.device.ID, err)
		return false
	}
	// Reserve part of the total deadline for persistence and alert evaluation.
	// A slow walk may leave useful partial samples, which can still be saved.
	networkBudget := engine.DeviceTimeout - min(5*time.Second, engine.DeviceTimeout/5)
	networkCtx, stopNetwork := context.WithTimeout(job.ctx, networkBudget)
	samples, interfaces, scans := engine.collectDevice(networkCtx, job.device, metrics)
	networkComplete := networkCtx.Err() == nil
	stopNetwork()
	// The total budget covers network, persistence and alert evaluation. Expired
	// jobs never start detached writes or release their worker before they exit.
	if job.ctx.Err() != nil {
		return false
	}
	saved := engine.persistMetricCollection(job.ctx, samples, interfaces, scans)
	success = networkComplete && saved
	if err := engine.evaluateAlerts(job.ctx, job.device, samples, interfaces); err != nil {
		log.Printf("evaluate alerts device=%d failed: %v", job.device.ID, err)
	}
	if networkComplete && success {
		engine.resolveHealthIncidents(job.ctx, job.device)
	}
	if job.ctx.Err() != nil {
		success = false
	}
	return success
}

// Both PostgreSQL sample batches are atomic. Attribute a batch result only to
// the metrics present in that batch; a walk aggregate is one stored sample.
func (engine Engine) persistMetricCollection(ctx context.Context, samples []MetricSample, interfaces []InterfaceMetricSample, scans []MetricScan) bool {
	byMetric := make(map[int64]*MetricScan, len(scans))
	for i := range scans {
		byMetric[scans[i].MetricID] = &scans[i]
	}
	record := func(metricID int64, at time.Time, err error) {
		scan := byMetric[metricID]
		if scan == nil {
			return
		}
		if err != nil {
			scan.Status = "failed"
			scan.Reason = "样本写入失败：" + err.Error()
			return
		}
		scan.SavedCount++
		if at.After(scan.LastValidSampleAt) {
			scan.LastValidSampleAt = at
		}
	}
	success := len(samples)+len(interfaces) > 0
	if len(samples) > 0 {
		err := engine.Store.SaveSamples(ctx, samples)
		if err != nil {
			log.Printf("save samples device=%d failed: %v", samples[0].DeviceID, err)
			success = false
		}
		for _, s := range samples {
			record(s.MetricID, s.CreatedAt, err)
		}
	}
	if len(interfaces) > 0 {
		err := engine.Store.SaveInterfaceSamples(ctx, interfaces)
		if err != nil {
			log.Printf("save interface samples device=%d failed: %v", interfaces[0].DeviceID, err)
			success = false
		}
		for _, s := range interfaces {
			record(s.MetricID, s.CreatedAt, err)
		}
	}
	if len(scans) > 0 {
		if store, ok := engine.Store.(interface {
			SaveMetricScans(context.Context, []MetricScan) error
		}); ok {
			if err := store.SaveMetricScans(ctx, scans); err != nil {
				log.Printf("save metric diagnostics device=%d: %v", scans[0].DeviceID, err)
				return false
			}
		}
	}
	return success
}
