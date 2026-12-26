package controller

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

func TestControllerJobOutcomeMetricsRegression(t *testing.T) {
	cfg := config.DefaultControllerConfig()
	cfg.ListenAddr = "127.0.0.1:9090"
	cfg.SecurityMode = security.SecurityModeLoopback
	cfg.Retry = config.RetryPolicy{MaxAttempts: 1}

	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	st := store.NewMemoryStore()
	srv, err := NewServer(cfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx := context.Background()

	// Register a worker.
	regResp, err := srv.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w-metrics",
		RegistrationId:     "reg-metrics-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     2,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// 1. Submit a 2-task job + request-id replay.
	subReq := &nexusv1.SubmitJobRequest{
		RequestId: "req-metrics-complete",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 50,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	}
	subResp, err := srv.SubmitJob(ctx, subReq)
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	replayResp, err := srv.SubmitJob(ctx, subReq)
	if err != nil {
		t.Fatalf("SubmitJob replay: %v", err)
	}
	if !replayResp.GetDeduplicated() || replayResp.GetJobId() != subResp.GetJobId() {
		t.Fatalf("expected deduplicated replay for %s, got %+v", subResp.GetJobId(), replayResp)
	}

	// Claim & complete both tasks, and replay the final ReportResult.
	var lastRep *nexusv1.ReportResultRequest
	for i := 0; i < 2; i++ {
		claimResp, err := srv.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
			WorkerId:           "w-metrics",
			SessionId:          regResp.GetSessionId(),
			SlotId:             "slot-1",
			ClaimId:            "claim-c-" + string(rune('a'+i)),
			SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		})
		if err != nil {
			t.Fatalf("ClaimTask %d: %v", i, err)
		}
		assign := claimResp.GetAssignment()
		if assign == nil {
			t.Fatalf("expected assignment %d, got no work", i)
		}
		cp := assign.GetCountPrimes()
		primes := int64(15)
		if cp.GetRangeStart() > 50 {
			primes = 10
		}
		lastRep = &nexusv1.ReportResultRequest{
			WorkerId:  "w-metrics",
			SessionId: regResp.GetSessionId(),
			TaskId:    assign.GetTaskId(),
			AttemptId: assign.GetAttemptId(),
			Outcome: &nexusv1.ReportResultRequest_Result{
				Result: &nexusv1.TaskResult{
					Output: &nexusv1.TaskResult_CountPrimes{
						CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: primes},
					},
				},
			},
		}
		repResp, err := srv.ReportResult(ctx, lastRep)
		if err != nil || !repResp.GetAccepted() {
			t.Fatalf("ReportResult %d: resp=%+v err=%v", i, repResp, err)
		}
	}
	// Duplicate final ReportResult must not inflate completed count.
	dupResp, err := srv.ReportResult(ctx, lastRep)
	if err != nil || !dupResp.GetAccepted() || !dupResp.GetDuplicate() {
		t.Fatalf("duplicate ReportResult: resp=%+v err=%v", dupResp, err)
	}

	// 2. Submit a job that fails via non-retryable task failure.
	failSub, err := srv.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-metrics-fail",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob fail: %v", err)
	}
	claimFail, err := srv.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId:           "w-metrics",
		SessionId:          regResp.GetSessionId(),
		SlotId:             "slot-1",
		ClaimId:            "claim-f-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claimFail.GetAssignment() == nil {
		t.Fatalf("ClaimTask fail: resp=%+v err=%v", claimFail, err)
	}
	failRepReq := &nexusv1.ReportResultRequest{
		WorkerId:  "w-metrics",
		SessionId: regResp.GetSessionId(),
		TaskId:    claimFail.GetAssignment().GetTaskId(),
		AttemptId: claimFail.GetAssignment().GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Failure{
			Failure: &nexusv1.TaskFailure{
				Code:      nexusv1.FailureCode_FAILURE_CODE_INVALID_INPUT,
				Message:   "non-retryable failure",
				Retryable: false,
			},
		},
	}
	if resp, err := srv.ReportResult(ctx, failRepReq); err != nil || !resp.GetAccepted() {
		t.Fatalf("ReportResult fail: resp=%+v err=%v", resp, err)
	}
	// Duplicate failure report must not inflate failed count.
	if resp, err := srv.ReportResult(ctx, failRepReq); err != nil || !resp.GetDuplicate() {
		t.Fatalf("duplicate ReportResult fail: resp=%+v err=%v", resp, err)
	}
	_ = failSub

	// 3. Submit a job and cancel it twice (idempotent replay).
	canSub, err := srv.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-metrics-cancel",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob cancel: %v", err)
	}
	if _, err := srv.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: canSub.GetJobId(), Reason: "test"}); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	if _, err := srv.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: canSub.GetJobId(), Reason: "test"}); err != nil {
		t.Fatalf("CancelJob replay: %v", err)
	}

	// 4. Verify metrics output and absence of high-cardinality labels.
	var buf bytes.Buffer
	srv.Metrics().WritePrometheus(&buf)
	out := buf.String()

	for _, want := range []string{
		"nexusgrid_jobs_submitted_total 3",
		`nexusgrid_jobs_completed_total{outcome="completed"} 1`,
		`nexusgrid_jobs_completed_total{outcome="failed"} 1`,
		`nexusgrid_jobs_completed_total{outcome="cancelled"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected metric %q in:\n%s", want, out)
		}
	}
	for _, forbidden := range []string{"job_id", "task_id", "attempt_id", "session_id", "worker_id"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("high-cardinality label %q leaked into metrics:\n%s", forbidden, out)
		}
	}

	// 5. Verify sweeper failure transition increments failed outcome once.
	expSub, err := srv.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-metrics-expire",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob expire: %v", err)
	}
	if err := st.SetRetryPolicy(config.RetryPolicy{MaxAttempts: 1}); err != nil {
		t.Fatalf("SetRetryPolicy: %v", err)
	}
	_ = expSub
	now := time.Now().UTC()
	st.SetClock(func() time.Time { return now })
	if _, err := st.ClaimTask(store.ClaimTaskParams{
		PrincipalID:        domain.PrincipalID("loopback:worker"),
		WorkerID:           "w-metrics",
		SessionID:          domain.SessionID(regResp.GetSessionId()),
		SlotID:             "slot-2",
		ClaimID:            "claim-exp-1",
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		LeaseDuration:      time.Second,
		AttemptDeadline:    2 * time.Second,
		SessionTimeout:     time.Minute,
	}); err != nil {
		t.Fatalf("ClaimTask expire: %v", err)
	}
	st.SetClock(func() time.Time { return now.Add(5 * time.Second) })
	_, _, failedJobs := st.ExpireLeasesAndSessionsWithOutcomes(time.Minute)
	if failedJobs != 1 {
		t.Fatalf("expected 1 failed job from lease expiration, got %d", failedJobs)
	}
}
