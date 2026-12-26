package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func BenchmarkMemoryStoreRecoveryClaimAndReport(b *testing.B) {
	b.ReportAllocs()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:           b.N + 10,
		MaxTotalTasks:     b.N + 10,
		MaxWorkers:        4,
		MaxSlotsPerWorker: 4,
		MaxAttemptHistory: (b.N + 10) * 3,
		MaxClaimRecords:   (b.N + 10) * 3,
	})
	st.SetClock(func() time.Time { return now })
	sess, _, err := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "bench-w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	if err != nil {
		b.Fatalf("RegisterWorker: %v", err)
	}

	for i := 0; i < b.N; i++ {
		jid := domain.JobID(fmt.Sprintf("job-%d", i))
		job, tasks := makeDistributedTestJobAndTasks(jid, 1)
		if _, _, err := st.SubmitJob(SubmitJobParams{
			RequestID:   domain.RequestID(fmt.Sprintf("req-%d", i)),
			Fingerprint: "fp",
			Job:         job,
			Tasks:       tasks,
		}); err != nil {
			b.Fatalf("SubmitJob: %v", err)
		}
	}

	agg := func(res []domain.TaskResult) (domain.JobResult, error) {
		return workloads.CountPrimesJobResult{PrimeCount: 1}, nil
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := st.ClaimTask(ClaimTaskParams{
			WorkerID:           "bench-w1",
			SessionID:          sess.SessionID,
			SlotID:             "slot-1",
			ClaimID:            domain.ClaimID(fmt.Sprintf("claim-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      15 * time.Second,
			AttemptDeadline:    60 * time.Second,
			SessionTimeout:     15 * time.Second,
		})
		if err != nil || out.NoWork {
			b.Fatalf("ClaimTask: %+v err=%v", out, err)
		}
		if _, err := st.ReportResult(ReportResultParams{
			WorkerID:  "bench-w1",
			SessionID: sess.SessionID,
			TaskID:    out.Task.ID,
			AttemptID: out.Attempt.ID,
			Result:    workloads.CountPrimesResult{PrimeCount: 1},
			Aggregate: agg,
		}); err != nil {
			b.Fatalf("ReportResult: %v", err)
		}
	}
}

func BenchmarkMemoryStoreRetryScheduling(b *testing.B) {
	b.ReportAllocs()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:           b.N + 10,
		MaxTotalTasks:     b.N + 10,
		MaxWorkers:        4,
		MaxSlotsPerWorker: 4,
		MaxAttemptHistory: (b.N + 10) * 3,
		MaxClaimRecords:   (b.N + 10) * 3,
	})
	st.SetClock(func() time.Time { return now })
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "bench-w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         1,
	})
	for i := 0; i < b.N; i++ {
		jid := domain.JobID(fmt.Sprintf("rjob-%d", i))
		job, tasks := makeDistributedTestJobAndTasks(jid, 1)
		_, _, _ = st.SubmitJob(SubmitJobParams{
			RequestID:   domain.RequestID(fmt.Sprintf("rreq-%d", i)),
			Fingerprint: "fp",
			Job:         job,
			Tasks:       tasks,
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := st.ClaimTask(ClaimTaskParams{
			WorkerID:           "bench-w1",
			SessionID:          sess.SessionID,
			SlotID:             "slot-1",
			ClaimID:            domain.ClaimID(fmt.Sprintf("rc-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      15 * time.Second,
			AttemptDeadline:    60 * time.Second,
			SessionTimeout:     15 * time.Second,
		})
		if err != nil || out.NoWork {
			b.Fatalf("ClaimTask: %+v err=%v", out, err)
		}
		if _, err := st.ReportResult(ReportResultParams{
			WorkerID:  "bench-w1",
			SessionID: sess.SessionID,
			TaskID:    out.Task.ID,
			AttemptID: out.Attempt.ID,
			Failure:   &domain.Failure{Code: domain.FailureCodeExecutionError, Message: "transient", Retryable: true},
		}); err != nil {
			b.Fatalf("ReportResult failure: %v", err)
		}
	}
}

func BenchmarkMemoryStoreExpireLeasesAndSessions(b *testing.B) {
	b.ReportAllocs()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	st := NewMemoryStore()
	st.SetClock(func() time.Time { return now })

	job, tasks := makeDistributedTestJobAndTasks("exp-bench", 100)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "exp-req", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "exp-w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         16,
	})
	for i := 1; i <= 16; i++ {
		_, _ = st.ClaimTask(ClaimTaskParams{
			WorkerID:           "exp-w1",
			SessionID:          sess.SessionID,
			SlotID:             domain.SlotID(fmt.Sprintf("slot-%d", i)),
			ClaimID:            domain.ClaimID(fmt.Sprintf("c-%d", i)),
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
			LeaseDuration:      15 * time.Second,
			AttemptDeadline:    60 * time.Second,
			SessionTimeout:     15 * time.Second,
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.ExpireLeasesAndSessions(15 * time.Second)
	}
}

func BenchmarkMemoryStoreConcurrentOperations(b *testing.B) {
	b.ReportAllocs()
	st := NewMemoryStoreWithLimits(StoreLimits{
		MaxJobs:           100000,
		MaxTotalTasks:     100000,
		MaxWorkers:        64,
		MaxSlotsPerWorker: 8,
		MaxAttemptHistory: 300000,
		MaxClaimRecords:   300000,
	})
	job, tasks := makeDistributedTestJobAndTasks("conc-bench", 1000)
	_, _, _ = st.SubmitJob(SubmitJobParams{RequestID: "conc-req", Fingerprint: "fp", Job: job, Tasks: tasks})
	sess, _, _ := st.RegisterWorker(RegisterWorkerParams{
		WorkerID:           "conc-w1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		TotalSlots:         8,
	})

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _, _, _ = st.GetJobDetails("conc-bench")
			_, _ = st.Heartbeat("conc-w1", sess.SessionID, 15*time.Second)
		}
	})
}
