package postgres_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func openBenchStore(b *testing.B) *postgres.PostgresStore {
	b.Helper()
	t := &testing.T{}
	// Load env check via requireTestDatabaseURL-equivalent.
	dbCfg, schema := openTestSchema(t)
	if t.Failed() || t.Skipped() {
		b.Skip("NEXUSGRID_TEST_DATABASE_URL not configured for Postgres benchmarks")
	}
	st, err := postgres.NewPostgresStore(context.Background(), postgres.Options{
		Database: dbCfg,
		Schema:   schema,
	})
	if err != nil {
		b.Fatalf("NewPostgresStore: %v", err)
	}
	b.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

func BenchmarkPostgresSubmitJob(b *testing.B) {
	st := openBenchStore(b)
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 1000, ChunkSize: 250}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		jobID := domain.JobID(fmt.Sprintf("bench-job-%d", i))
		reqID := domain.RequestID(fmt.Sprintf("bench-req-%d", i))
		parts, _ := w.Partition(jobID, spec)
		tasks := make([]*domain.Task, 0, len(parts))
		for _, p := range parts {
			tasks = append(tasks, &domain.Task{
				ID: p.ID, JobID: jobID, Ordinal: p.Ordinal, Workload: w.ID(), Input: p.Input, State: domain.TaskStatePending,
			})
		}
		job := &domain.Job{
			ID: jobID, RequestID: reqID, Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
		}
		if _, _, err := st.SubmitJob(store.SubmitJobParams{
			RequestID: reqID, Fingerprint: "fp", Job: job, Tasks: tasks,
		}); err != nil {
			b.Fatalf("SubmitJob: %v", err)
		}
	}
}

func BenchmarkPostgresClaimRenewReportAndGetJob(b *testing.B) {
	st := openBenchStore(b)
	w := workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits())
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100000, ChunkSize: 100} // 1000 tasks
	parts, _ := w.Partition("bench-job", spec)
	tasks := make([]*domain.Task, 0, len(parts))
	for _, p := range parts {
		tasks = append(tasks, &domain.Task{
			ID: p.ID, JobID: "bench-job", Ordinal: p.Ordinal, Workload: w.ID(), Input: p.Input, State: domain.TaskStatePending,
		})
	}
	job := &domain.Job{
		ID: "bench-job", RequestID: "bench-req", Workload: w.ID(), WorkloadVersion: w.Version(), Input: spec, State: domain.JobStatePending,
	}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{
		RequestID: "bench-req", Fingerprint: "fp", Job: job, Tasks: tasks,
	}); err != nil {
		b.Fatalf("SubmitJob: %v", err)
	}
	sess, _, err := st.RegisterWorker(store.RegisterWorkerParams{
		WorkerID: "bench-w", RegistrationID: "bench-reg", SupportedWorkloads: []domain.WorkloadID{w.ID()}, TotalSlots: 8,
	})
	if err != nil {
		b.Fatalf("RegisterWorker: %v", err)
	}

	var seq atomic.Int64
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i >= len(tasks) {
			break
		}
		cid := domain.ClaimID(fmt.Sprintf("bc-%d", seq.Add(1)))
		out, err := st.ClaimTask(store.ClaimTaskParams{
			WorkerID: sess.WorkerID, SessionID: sess.SessionID, SlotID: "s0", ClaimID: cid,
			SupportedWorkloads: []domain.WorkloadID{w.ID()},
			LeaseDuration:      5 * time.Second, AttemptDeadline: 15 * time.Second, SessionTimeout: 10 * time.Second,
		})
		if err != nil || out.NoWork {
			b.Fatalf("ClaimTask: (%+v, %v)", out, err)
		}
		if _, err := st.RenewLease(sess.WorkerID, sess.SessionID, out.Task.ID, out.Attempt.ID, 5*time.Second, 10*time.Second); err != nil {
			b.Fatalf("RenewLease: %v", err)
		}
		if _, err := st.GetJob("bench-job"); err != nil {
			b.Fatalf("GetJob: %v", err)
		}
		if _, err := st.ReportResult(store.ReportResultParams{
			WorkerID: sess.WorkerID, SessionID: sess.SessionID, TaskID: out.Task.ID, AttemptID: out.Attempt.ID,
			Result: workloads.CountPrimesResult{PrimeCount: 1}, ValidateResult: w.ValidateResult, Aggregate: w.Aggregate,
		}); err != nil {
			b.Fatalf("ReportResult: %v", err)
		}
	}
}
