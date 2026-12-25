package controller

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func startTestControllerWithStore(t *testing.T, cfg config.ControllerConfig, st store.DistributedStore) (*Server, nexusv1.JobServiceClient, nexusv1.WorkerServiceClient) {
	t.Helper()
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	srv, err := NewServer(cfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		t.Fatalf("StartWithListener: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})

	conn, err := grpc.NewClient(srv.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})
	return srv, nexusv1.NewJobServiceClient(conn), nexusv1.NewWorkerServiceClient(conn)
}

// TestPrimaryAcceptanceScenarioWorkerLossAndRecovery deterministically verifies Section 18:
// - Range 1..100,000, chunk size 25,000 (4 tasks), 2 workers.
// - Worker A completes Tasks 1..3; Worker B claims Task 4 (75,001..100,000) and is terminated before reporting.
// - Worker B's attempt expires, Task 4 returns to Pending, backoff prevents premature claim.
// - Worker A claims Attempt 2, computes 2,199, controller accepts once, Tasks 1..3 are not rerun.
// - Delayed report from Worker B is rejected; final state is COMPLETED with aggregate 9,592.
func TestPrimaryAcceptanceScenarioWorkerLossAndRecovery(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	cfg := config.DefaultControllerConfig()
	st := store.NewMemoryStoreWithLimits(store.StoreLimits{
		MaxJobs:           cfg.MaxJobs,
		MaxTotalTasks:     cfg.MaxTotalTasks,
		MaxWorkers:        cfg.MaxWorkers,
		MaxSlotsPerWorker: cfg.MaxSlotsPerWorker,
		RetryPolicy:       cfg.Retry,
	})
	st.SetClock(getNow)

	_, jobClient, workerClient := startTestControllerWithStore(t, cfg, st)

	subResp, err := jobClient.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-primary-accept",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 25000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	jobID := subResp.GetJobId()

	regA, err := workerClient.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "worker-a", RegistrationId: "reg-a-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker A: %v", err)
	}
	regB, err := workerClient.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "worker-b", RegistrationId: "reg-b-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker B: %v", err)
	}

	// Worker A executes and reports Tasks 1..3 deterministically.
	for i := 1; i <= 3; i++ {
		claimResp, err := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
			WorkerId: "worker-a", SessionId: regA.GetSessionId(), SlotId: "slot-1",
			ClaimId:            "claim-a-" + string(rune('0'+i)),
			SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		})
		if err != nil || claimResp.GetAssignment() == nil {
			t.Fatalf("Worker A claim %d failed: resp=%v err=%v", i, claimResp, err)
		}
		a := claimResp.GetAssignment()
		cnt, err := workloads.CountPrimesInRange(ctx, a.GetCountPrimes().GetRangeStart(), a.GetCountPrimes().GetRangeEnd())
		if err != nil {
			t.Fatalf("CountPrimesInRange: %v", err)
		}
		rep, err := workerClient.ReportResult(ctx, &nexusv1.ReportResultRequest{
			WorkerId: "worker-a", SessionId: regA.GetSessionId(), TaskId: a.GetTaskId(), AttemptId: a.GetAttemptId(),
			Outcome: &nexusv1.ReportResultRequest_Result{
				Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: cnt}}},
			},
		})
		if err != nil || !rep.GetAccepted() {
			t.Fatalf("Worker A report %d failed: rep=%v err=%v", i, rep, err)
		}
	}

	// Worker B claims Task 4 (75,001..100,000) and is terminated before reporting.
	claimB, err := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "worker-b", SessionId: regB.GetSessionId(), SlotId: "slot-1",
		ClaimId:            "claim-b-4",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claimB.GetAssignment() == nil {
		t.Fatalf("Worker B claim Task 4 failed: resp=%v err=%v", claimB, err)
	}
	assignB := claimB.GetAssignment()
	if assignB.GetCountPrimes().GetRangeStart() != 75001 || assignB.GetCountPrimes().GetRangeEnd() != 100000 {
		t.Fatalf("expected Task 4 range 75001..100000, got %+v", assignB.GetCountPrimes())
	}

	// Worker B stops heartbeating / lease expires (16s > 15s). Worker A keeps heartbeating.
	for _, step := range []time.Duration{5 * time.Second, 5 * time.Second, 6 * time.Second} {
		advance(step)
		if _, err := workerClient.Heartbeat(ctx, &nexusv1.HeartbeatRequest{
			WorkerId: "worker-a", SessionId: regA.GetSessionId(), AvailableSlots: 1,
		}); err != nil {
			t.Fatalf("Worker A heartbeat: %v", err)
		}
	}
	expAtts, expSess := st.ExpireLeasesAndSessions(cfg.SessionTimeout)
	if expAtts != 1 || expSess != 1 {
		t.Fatalf("expected 1 expired attempt and 1 expired session, got (%d, %d)", expAtts, expSess)
	}

	// 1. Worker B's attempt is Expired.
	attB, err := st.GetAttempt(domain.AttemptID(assignB.GetAttemptId()))
	if err != nil || attB.State != domain.AttemptStateExpired {
		t.Fatalf("expected Worker B attempt Expired, got %+v err=%v", attB, err)
	}

	// 2. Task 4 returned to Pending with 1s backoff.
	getMid, err := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: jobID})
	if err != nil {
		t.Fatalf("GetJob mid: %v", err)
	}
	if getMid.GetProgress().GetPendingTasks() != 1 || getMid.GetProgress().GetRetryingTasks() != 1 || getMid.GetProgress().GetCompletedTasks() != 3 {
		t.Fatalf("unexpected mid progress: %+v", getMid.GetProgress())
	}

	// 3. Backoff prevents premature reassignment before 1s.
	advance(500 * time.Millisecond)
	premature, err := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "worker-a", SessionId: regA.GetSessionId(), SlotId: "slot-1",
		ClaimId:            "claim-a-premature",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || premature.GetNoWork() == nil {
		t.Fatalf("expected NoWork during backoff, got %v err=%v", premature, err)
	}

	// 4. Advance past 1s backoff: Worker A claims fresh Attempt 2 for Task 4.
	advance(500 * time.Millisecond)
	claimRetry, err := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "worker-a", SessionId: regA.GetSessionId(), SlotId: "slot-1",
		ClaimId:            "claim-a-retry-4",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claimRetry.GetAssignment() == nil {
		t.Fatalf("expected Worker A to claim Task 4 retry, got %v err=%v", claimRetry, err)
	}
	assignA2 := claimRetry.GetAssignment()
	if assignA2.GetTaskId() != assignB.GetTaskId() || assignA2.GetAttemptNumber() != 2 || assignA2.GetAttemptId() == assignB.GetAttemptId() {
		t.Fatalf("unexpected retry assignment: %+v", assignA2)
	}

	// 5. Worker A computes 2,199 and reports once.
	cnt4, err := workloads.CountPrimesInRange(ctx, assignA2.GetCountPrimes().GetRangeStart(), assignA2.GetCountPrimes().GetRangeEnd())
	if err != nil || cnt4 != 2199 {
		t.Fatalf("expected Task 4 prime count 2199, got %d err=%v", cnt4, err)
	}
	repA2, err := workerClient.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "worker-a", SessionId: regA.GetSessionId(), TaskId: assignA2.GetTaskId(), AttemptId: assignA2.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: cnt4}}},
		},
	})
	if err != nil || !repA2.GetAccepted() || repA2.GetDuplicate() {
		t.Fatalf("expected Worker A retry result accepted once, got %+v err=%v", repA2, err)
	}

	// 8. Delayed stale report from Worker B is rejected.
	repStaleB, err := workerClient.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "worker-b", SessionId: regB.GetSessionId(), TaskId: assignB.GetTaskId(), AttemptId: assignB.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 999}}},
		},
	})
	if err != nil || repStaleB.GetAccepted() {
		t.Fatalf("expected stale report from Worker B to be rejected, got %+v err=%v", repStaleB, err)
	}

	// 7, 9, 10. Tasks 1..3 were not rerun (AttemptCount=1), final job COMPLETED with 9,592.
	getFinal, err := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: jobID})
	if err != nil {
		t.Fatalf("GetJob final: %v", err)
	}
	if getFinal.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected JOB_STATE_COMPLETED, got %s", getFinal.GetState())
	}
	if got := getFinal.GetResult().GetCountPrimes().GetPrimeCount(); got != 9592 {
		t.Fatalf("expected final aggregate 9592, got %d", got)
	}
	if len(getFinal.GetTasks()) != 4 {
		t.Fatalf("expected 4 task statuses, got %d", len(getFinal.GetTasks()))
	}
	for i := 0; i < 3; i++ {
		if getFinal.GetTasks()[i].GetAttemptCount() != 1 {
			t.Fatalf("expected Task %d AttemptCount=1 (not rerun), got %d", i+1, getFinal.GetTasks()[i].GetAttemptCount())
		}
	}
	if getFinal.GetTasks()[3].GetAttemptCount() != 2 {
		t.Fatalf("expected Task 4 AttemptCount=2, got %d", getFinal.GetTasks()[3].GetAttemptCount())
	}
}

func TestControllerIntegrationConcurrentJobsAndExhaustion(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	getNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	cfg := config.DefaultControllerConfig()
	st := store.NewMemoryStoreWithLimits(store.StoreLimits{
		MaxJobs:           cfg.MaxJobs,
		MaxTotalTasks:     cfg.MaxTotalTasks,
		MaxWorkers:        cfg.MaxWorkers,
		MaxSlotsPerWorker: cfg.MaxSlotsPerWorker,
		RetryPolicy:       cfg.Retry,
	})
	st.SetClock(getNow)

	_, jobClient, workerClient := startTestControllerWithStore(t, cfg, st)

	// Submit Job 1 (succeeds after 2 transient failures) and Job 2 (exhausts 3 attempts).
	j1, err := jobClient.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-j1", Workload: string(workloads.CountPrimesV1), ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100}},
	})
	if err != nil {
		t.Fatalf("SubmitJob j1: %v", err)
	}
	j2, err := jobClient.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-j2", Workload: string(workloads.CountPrimesV1), ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100}},
	})
	if err != nil {
		t.Fatalf("SubmitJob j2: %v", err)
	}

	reg, _ := workerClient.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w-int", RegistrationId: "reg-int",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 2,
	})

	// Claim both tasks.
	c1, _ := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w-int", SessionId: reg.GetSessionId(), SlotId: "slot-1", ClaimId: "c1-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	c2, _ := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w-int", SessionId: reg.GetSessionId(), SlotId: "slot-2", ClaimId: "c2-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})

	// Fail both twice transiently.
	for attempt := 1; attempt <= 2; attempt++ {
		if attempt > 1 {
			advance(3 * time.Second)
			c1, _ = workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
				WorkerId: "w-int", SessionId: reg.GetSessionId(), SlotId: "slot-1", ClaimId: "c1-" + string(rune('0'+attempt)),
				SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
			})
			c2, _ = workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
				WorkerId: "w-int", SessionId: reg.GetSessionId(), SlotId: "slot-2", ClaimId: "c2-" + string(rune('0'+attempt)),
				SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
			})
		}
		for _, a := range []*nexusv1.TaskAssignment{c1.GetAssignment(), c2.GetAssignment()} {
			rep, err := workerClient.ReportResult(ctx, &nexusv1.ReportResultRequest{
				WorkerId: "w-int", SessionId: reg.GetSessionId(), TaskId: a.GetTaskId(), AttemptId: a.GetAttemptId(),
				Outcome: &nexusv1.ReportResultRequest_Failure{
					Failure: &nexusv1.TaskFailure{Code: nexusv1.FailureCode_FAILURE_CODE_EXECUTION_ERROR, Message: "transient", Retryable: true},
				},
			})
			if err != nil || !rep.GetAccepted() {
				t.Fatalf("transient failure report %d: %+v err=%v", attempt, rep, err)
			}
		}
	}

	// On Attempt 3: Job 1 succeeds (25 primes), Job 2 fails again -> exhausts budget!
	advance(3 * time.Second)
	c1Final, _ := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w-int", SessionId: reg.GetSessionId(), SlotId: "slot-1", ClaimId: "c1-3",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	c2Final, _ := workerClient.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w-int", SessionId: reg.GetSessionId(), SlotId: "slot-2", ClaimId: "c2-3",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	_, _ = workerClient.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w-int", SessionId: reg.GetSessionId(),
		TaskId: c1Final.GetAssignment().GetTaskId(), AttemptId: c1Final.GetAssignment().GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 25}}},
		},
	})
	_, _ = workerClient.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w-int", SessionId: reg.GetSessionId(),
		TaskId: c2Final.GetAssignment().GetTaskId(), AttemptId: c2Final.GetAssignment().GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Failure{
			Failure: &nexusv1.TaskFailure{Code: nexusv1.FailureCode_FAILURE_CODE_EXECUTION_ERROR, Message: "still failing", Retryable: true},
		},
	})

	g1, _ := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: j1.GetJobId()})
	g2, _ := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: j2.GetJobId()})
	if g1.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED || g1.GetResult().GetCountPrimes().GetPrimeCount() != 25 {
		t.Fatalf("expected j1 COMPLETED with 25, got %+v", g1)
	}
	if g2.GetState() != nexusv1.JobState_JOB_STATE_FAILED {
		t.Fatalf("expected j2 FAILED after retry exhaustion, got %s", g2.GetState())
	}
}

func TestGetJobScalabilityAndPagination(t *testing.T) {
	ctx := context.Background()
	cfg := config.DefaultControllerConfig()
	cfg.MaxTotalTasks = 5000
	cfg.MaxMessageSize = 32 * 1024 // tight 32 KiB limit to verify byte-budget trimming
	srv, err := NewDefaultServer(cfg)
	if err != nil {
		t.Fatalf("NewDefaultServer: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		t.Fatalf("StartWithListener: %v", err)
	}
	defer func() { _ = srv.Shutdown(ctx) }()

	conn, err := grpc.NewClient(srv.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	defer conn.Close()
	jobClient := nexusv1.NewJobServiceClient(conn)

	// Submit a 1500-task job.
	sub, err := jobClient.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "scale-req",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 150000},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	// SummaryOnly polling returns 0 tasks.
	sumResp, err := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: sub.GetJobId(), SummaryOnly: true})
	if err != nil || len(sumResp.GetTasks()) != 0 || sumResp.GetProgress().GetTotalTasks() != 1500 {
		t.Fatalf("SummaryOnly GetJob: len=%d progress=%+v err=%v", len(sumResp.GetTasks()), sumResp.GetProgress(), err)
	}

	// Default GetJob is bounded and never exceeds MaxMessageSize.
	page1, err := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: sub.GetJobId()})
	if err != nil {
		t.Fatalf("GetJob page1: %v", err)
	}
	if !page1.GetTasksTruncated() || len(page1.GetTasks()) == 0 || page1.GetNextTaskOffset() <= 0 {
		t.Fatalf("expected truncated bounded response, got len=%d truncated=%v next=%d",
			len(page1.GetTasks()), page1.GetTasksTruncated(), page1.GetNextTaskOffset())
	}

	// Negative pagination arguments are rejected.
	if _, err := jobClient.GetJob(ctx, &nexusv1.GetJobRequest{JobId: sub.GetJobId(), TaskOffset: -1}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for negative task_offset, got %v", err)
	}
}
