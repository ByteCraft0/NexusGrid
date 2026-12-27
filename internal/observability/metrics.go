package observability

import (
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics records bounded, low-cardinality operational metrics for the NexusGrid controller.
// High-cardinality identifiers (job_id, task_id, attempt_id, session_id, worker_id) are never used as labels.
type Metrics struct {
	jobsSubmitted  atomic.Int64
	jobsCompleted  atomic.Int64
	jobsFailed     atomic.Int64
	jobsCancelled  atomic.Int64
	taskClaims     atomic.Int64
	tasksSucceeded atomic.Int64
	tasksFailed    atomic.Int64
	taskRetries    atomic.Int64
	leaseExpiries  atomic.Int64
	recoveryEvents atomic.Int64
	dbErrors       atomic.Int64
	activeWorkers  atomic.Int64
	slotsTotal     atomic.Int64
	slotsUsed      atomic.Int64

	rpcMu     sync.RWMutex
	rpcCounts map[rpcKey]*atomic.Int64
	rpcDurSum map[string]*atomic.Int64 // nanoseconds
	rpcDurCnt map[string]*atomic.Int64
}

type rpcKey struct {
	method string
	code   string
}

// NewMetrics creates an initialized Metrics registry.
func NewMetrics() *Metrics {
	return &Metrics{
		rpcCounts: make(map[rpcKey]*atomic.Int64),
		rpcDurSum: make(map[string]*atomic.Int64),
		rpcDurCnt: make(map[string]*atomic.Int64),
	}
}

func (m *Metrics) IncJobSubmitted() { m.jobsSubmitted.Add(1) }

func (m *Metrics) IncJobOutcome(outcome string) {
	switch outcome {
	case "completed":
		m.jobsCompleted.Add(1)
	case "failed":
		m.jobsFailed.Add(1)
	case "cancelled":
		m.jobsCancelled.Add(1)
	}
}

func (m *Metrics) IncTaskClaim() { m.taskClaims.Add(1) }

func (m *Metrics) IncTaskCompletion(succeeded bool) {
	if succeeded {
		m.tasksSucceeded.Add(1)
	} else {
		m.tasksFailed.Add(1)
	}
}

func (m *Metrics) IncTaskRetry() { m.taskRetries.Add(1) }
func (m *Metrics) AddLeaseExpirations(n int64) {
	if n > 0 {
		m.leaseExpiries.Add(n)
	}
}
func (m *Metrics) AddRecoveryEvents(n int64) {
	if n > 0 {
		m.recoveryEvents.Add(n)
	}
}
func (m *Metrics) IncDBError() { m.dbErrors.Add(1) }

func (m *Metrics) SetWorkerCapacity(activeWorkers, totalSlots, usedSlots int64) {
	m.activeWorkers.Store(activeWorkers)
	m.slotsTotal.Store(totalSlots)
	m.slotsUsed.Store(usedSlots)
}

func (m *Metrics) ObserveRPC(method, code string, dur time.Duration) {
	if method == "" {
		method = "unknown"
	}
	if code == "" {
		code = "OK"
	}
	key := rpcKey{method: method, code: code}

	m.rpcMu.RLock()
	cnt := m.rpcCounts[key]
	dSum := m.rpcDurSum[method]
	dCnt := m.rpcDurCnt[method]
	m.rpcMu.RUnlock()

	if cnt == nil || dSum == nil || dCnt == nil {
		m.rpcMu.Lock()
		if m.rpcCounts[key] == nil {
			m.rpcCounts[key] = &atomic.Int64{}
		}
		if m.rpcDurSum[method] == nil {
			m.rpcDurSum[method] = &atomic.Int64{}
		}
		if m.rpcDurCnt[method] == nil {
			m.rpcDurCnt[method] = &atomic.Int64{}
		}
		cnt = m.rpcCounts[key]
		dSum = m.rpcDurSum[method]
		dCnt = m.rpcDurCnt[method]
		m.rpcMu.Unlock()
	}

	cnt.Add(1)
	dSum.Add(dur.Nanoseconds())
	dCnt.Add(1)
}

// WritePrometheus writes all metrics in Prometheus text exposition format (v0.0.4).
func (m *Metrics) WritePrometheus(w io.Writer) {
	fmt.Fprintln(w, "# HELP nexusgrid_jobs_submitted_total Total jobs submitted to the controller.")
	fmt.Fprintln(w, "# TYPE nexusgrid_jobs_submitted_total counter")
	fmt.Fprintf(w, "nexusgrid_jobs_submitted_total %d\n", m.jobsSubmitted.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_jobs_completed_total Total jobs reaching a terminal state by outcome.")
	fmt.Fprintln(w, "# TYPE nexusgrid_jobs_completed_total counter")
	fmt.Fprintf(w, "nexusgrid_jobs_completed_total{outcome=\"completed\"} %d\n", m.jobsCompleted.Load())
	fmt.Fprintf(w, "nexusgrid_jobs_completed_total{outcome=\"failed\"} %d\n", m.jobsFailed.Load())
	fmt.Fprintf(w, "nexusgrid_jobs_completed_total{outcome=\"cancelled\"} %d\n", m.jobsCancelled.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_task_claims_total Total task attempts claimed by workers.")
	fmt.Fprintln(w, "# TYPE nexusgrid_task_claims_total counter")
	fmt.Fprintf(w, "nexusgrid_task_claims_total %d\n", m.taskClaims.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_task_completions_total Total task results reported by outcome.")
	fmt.Fprintln(w, "# TYPE nexusgrid_task_completions_total counter")
	fmt.Fprintf(w, "nexusgrid_task_completions_total{outcome=\"succeeded\"} %d\n", m.tasksSucceeded.Load())
	fmt.Fprintf(w, "nexusgrid_task_completions_total{outcome=\"failed\"} %d\n", m.tasksFailed.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_task_retries_total Total task attempts scheduled for retry.")
	fmt.Fprintln(w, "# TYPE nexusgrid_task_retries_total counter")
	fmt.Fprintf(w, "nexusgrid_task_retries_total %d\n", m.taskRetries.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_lease_expirations_total Total task leases expired by the controller sweeper.")
	fmt.Fprintln(w, "# TYPE nexusgrid_lease_expirations_total counter")
	fmt.Fprintf(w, "nexusgrid_lease_expirations_total %d\n", m.leaseExpiries.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_recovery_events_total Total controller startup recovery events.")
	fmt.Fprintln(w, "# TYPE nexusgrid_recovery_events_total counter")
	fmt.Fprintf(w, "nexusgrid_recovery_events_total %d\n", m.recoveryEvents.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_db_errors_total Total database operation failures observed by the controller.")
	fmt.Fprintln(w, "# TYPE nexusgrid_db_errors_total counter")
	fmt.Fprintf(w, "nexusgrid_db_errors_total %d\n", m.dbErrors.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_active_workers Current number of active registered workers.")
	fmt.Fprintln(w, "# TYPE nexusgrid_active_workers gauge")
	fmt.Fprintf(w, "nexusgrid_active_workers %d\n", m.activeWorkers.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_worker_slots_total Total advertised execution slots across active workers.")
	fmt.Fprintln(w, "# TYPE nexusgrid_worker_slots_total gauge")
	fmt.Fprintf(w, "nexusgrid_worker_slots_total %d\n", m.slotsTotal.Load())

	fmt.Fprintln(w, "# HELP nexusgrid_worker_slots_used Currently occupied execution slots across active workers.")
	fmt.Fprintln(w, "# TYPE nexusgrid_worker_slots_used gauge")
	fmt.Fprintf(w, "nexusgrid_worker_slots_used %d\n", m.slotsUsed.Load())

	m.rpcMu.RLock()
	keys := make([]rpcKey, 0, len(m.rpcCounts))
	for k := range m.rpcCounts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		return keys[i].code < keys[j].code
	})
	methods := make([]string, 0, len(m.rpcDurCnt))
	for method := range m.rpcDurCnt {
		methods = append(methods, method)
	}
	sort.Strings(methods)

	fmt.Fprintln(w, "# HELP nexusgrid_rpc_requests_total Total gRPC requests handled by method and status code.")
	fmt.Fprintln(w, "# TYPE nexusgrid_rpc_requests_total counter")
	for _, k := range keys {
		fmt.Fprintf(w, "nexusgrid_rpc_requests_total{method=%q,code=%q} %d\n", k.method, k.code, m.rpcCounts[k].Load())
	}

	fmt.Fprintln(w, "# HELP nexusgrid_rpc_duration_seconds Total gRPC request duration in seconds by method.")
	fmt.Fprintln(w, "# TYPE nexusgrid_rpc_duration_seconds summary")
	for _, method := range methods {
		sumSec := float64(m.rpcDurSum[method].Load()) / 1e9
		cnt := m.rpcDurCnt[method].Load()
		fmt.Fprintf(w, "nexusgrid_rpc_duration_seconds_sum{method=%q} %.6f\n", method, sumSec)
		fmt.Fprintf(w, "nexusgrid_rpc_duration_seconds_count{method=%q} %d\n", method, cnt)
	}
	m.rpcMu.RUnlock()
}
