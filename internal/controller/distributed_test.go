package controller

import (
	"context"
	"net"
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

func startTestServer(t *testing.T, cfg config.ControllerConfig, st *store.MemoryStore) (*Server, nexusv1.JobServiceClient, nexusv1.WorkerServiceClient, func()) {
	t.Helper()
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	if st == nil {
		st = store.NewMemoryStoreWithLimits(store.StoreLimits{
			MaxJobs:           cfg.MaxJobs,
			MaxTotalTasks:     cfg.MaxTotalTasks,
			MaxWorkers:        cfg.MaxWorkers,
			MaxSlotsPerWorker: cfg.MaxSlotsPerWorker,
		})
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

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		_ = srv.Shutdown(context.Background())
		t.Fatalf("grpc.NewClient: %v", err)
	}

	cleanup := func() {
		_ = conn.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	return srv, nexusv1.NewJobServiceClient(conn), nexusv1.NewWorkerServiceClient(conn), cleanup
}

func TestControllerInvalidBindAddressRejected(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:9090", "192.168.1.5:9090", "[::]:9090", "invalid"} {
		cfg := config.DefaultControllerConfig()
		cfg.ListenAddr = addr
		if _, err := NewDefaultServer(cfg); err == nil {
			t.Fatalf("expected error for non-loopback/invalid listen addr %q", addr)
		}
	}
}

func TestControllerJobServiceLifecycleAndIdempotency(t *testing.T) {
	cfg := config.DefaultControllerConfig()
	_, jobCli, _, cleanup := startTestServer(t, cfg, nil)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Submit valid job.
	sub1, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 25000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob failed: %v", err)
	}
	if sub1.GetDeduplicated() || sub1.GetState() != nexusv1.JobState_JOB_STATE_PENDING {
		t.Fatalf("unexpected SubmitJobResponse: %+v", sub1)
	}

	// Identical replay returns same job_id with deduplicated=true.
	sub2, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 25000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob replay failed: %v", err)
	}
	if !sub2.GetDeduplicated() || sub2.GetJobId() != sub1.GetJobId() {
		t.Fatalf("expected deduplicated %s, got %+v", sub1.GetJobId(), sub2)
	}

	// Conflicting replay rejected.
	_, err = jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 10000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on conflicting replay, got %v", err)
	}

	// Unsupported workload rejected.
	_, err = jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-bad",
		Workload:  "shell_exec_v1",
		ChunkSize: 10,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 10},
		},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on unsupported workload, got %v", err)
	}

	// GetJob returns progress.
	got, err := jobCli.GetJob(ctx, &nexusv1.GetJobRequest{JobId: sub1.GetJobId()})
	if err != nil {
		t.Fatalf("GetJob failed: %v", err)
	}
	if got.GetProgress().GetTotalTasks() != 4 || got.GetProgress().GetPendingTasks() != 4 {
		t.Fatalf("unexpected progress: %+v", got.GetProgress())
	}

	// CancelJob cancels job and all tasks.
	can, err := jobCli.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: sub1.GetJobId(), Reason: "stop"})
	if err != nil {
		t.Fatalf("CancelJob failed: %v", err)
	}
	if can.GetState() != nexusv1.JobState_JOB_STATE_CANCELLED {
		t.Fatalf("expected cancelled state, got %s", can.GetState())
	}
}

func TestControllerWorkerServiceEndToEndRPCs(t *testing.T) {
	cfg := config.DefaultControllerConfig()
	_, jobCli, workerCli, cleanup := startTestServer(t, cfg, nil)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Register worker with unsupported workload rejected.
	_, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w-bad",
		SupportedWorkloads: []string{"unknown_workload"},
		AvailableSlots:     1,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for unsupported workload, got %v", err)
	}

	// Register valid worker.
	regResp, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker failed: %v", err)
	}

	// Heartbeat succeeds.
	hbResp, err := workerCli.Heartbeat(ctx, &nexusv1.HeartbeatRequest{
		WorkerId:       "w1",
		SessionId:      regResp.GetSessionId(),
		AvailableSlots: 1,
	})
	if err != nil || !hbResp.GetAcknowledged() || !hbResp.GetSessionValid() {
		t.Fatalf("Heartbeat failed: resp=%+v err=%v", hbResp, err)
	}

	// ClaimTask when queue is empty returns NoWork.
	claimEmpty, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId:           "w1",
		SessionId:          regResp.GetSessionId(),
		SlotId:             "slot-1",
		ClaimId:            "claim-empty",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claimEmpty.GetNoWork() == nil {
		t.Fatalf("expected NoWork, got resp=%+v err=%v", claimEmpty, err)
	}

	// Submit a 1-task job (1..100 -> 25 primes).
	subResp, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-e2e",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob failed: %v", err)
	}

	// ClaimTask returns assignment.
	claimResp, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId:           "w1",
		SessionId:          regResp.GetSessionId(),
		SlotId:             "slot-1",
		ClaimId:            "claim-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claimResp.GetAssignment() == nil {
		t.Fatalf("expected assignment, got resp=%+v err=%v", claimResp, err)
	}
	assign := claimResp.GetAssignment()

	// RenewLease succeeds.
	renResp, err := workerCli.RenewLease(ctx, &nexusv1.RenewLeaseRequest{
		WorkerId:  "w1",
		SessionId: regResp.GetSessionId(),
		TaskId:    assign.GetTaskId(),
		AttemptId: assign.GetAttemptId(),
	})
	if err != nil || !renResp.GetRenewed() {
		t.Fatalf("RenewLease failed: resp=%+v err=%v", renResp, err)
	}

	// Wrong worker cannot renew lease.
	renWrong, err := workerCli.RenewLease(ctx, &nexusv1.RenewLeaseRequest{
		WorkerId:  "w-other",
		SessionId: regResp.GetSessionId(),
		TaskId:    assign.GetTaskId(),
		AttemptId: assign.GetAttemptId(),
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for wrong worker RenewLease, got resp=%+v err=%v", renWrong, err)
	}

	// ReportResult with negative prime count rejected by validation.
	badRep, err := workerCli.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId:  "w1",
		SessionId: regResp.GetSessionId(),
		TaskId:    assign.GetTaskId(),
		AttemptId: assign.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{
				Output: &nexusv1.TaskResult_CountPrimes{
					CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: -1},
				},
			},
		},
	})
	if err != nil || badRep.GetAccepted() {
		t.Fatalf("expected negative prime count rejection, got resp=%+v err=%v", badRep, err)
	}

	// Valid ReportResult accepted and completes job.
	repResp, err := workerCli.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId:  "w1",
		SessionId: regResp.GetSessionId(),
		TaskId:    assign.GetTaskId(),
		AttemptId: assign.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{
				Output: &nexusv1.TaskResult_CountPrimes{
					CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 25},
				},
			},
		},
	})
	if err != nil || !repResp.GetAccepted() || repResp.GetDuplicate() {
		t.Fatalf("ReportResult failed: resp=%+v err=%v", repResp, err)
	}

	gotJob, err := jobCli.GetJob(ctx, &nexusv1.GetJobRequest{JobId: subResp.GetJobId()})
	if err != nil {
		t.Fatalf("GetJob failed: %v", err)
	}
	if gotJob.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED || gotJob.GetResult().GetCountPrimes().GetPrimeCount() != 25 {
		t.Fatalf("unexpected completed job: %+v", gotJob)
	}
}

func TestControllerStartAddrFailureCodesAndEdgeCases(t *testing.T) {
	// Exercise failure code conversions round-trip.
	codesList := []domain.FailureCode{
		domain.FailureCodeUnspecified,
		domain.FailureCodeInvalidInput,
		domain.FailureCodeExecutionError,
		domain.FailureCodeDeadlineExceeded,
		domain.FailureCodeLeaseExpired,
		domain.FailureCodeCancelled,
		domain.FailureCodeWorkerLost,
		domain.FailureCodeInternal,
	}
	for _, c := range codesList {
		if got := fromProtoFailureCode(toProtoFailureCode(c)); got != c {
			t.Fatalf("failure code round-trip mismatch: %s -> %s", c, got)
		}
	}

	// Test Server.Start() + Server.Addr() + WorkerRegistry.GetSession() + ReportResult failure.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()

	cfg := config.DefaultControllerConfig()
	cfg.ListenAddr = addr
	srv, err := NewDefaultServer(cfg)
	if err != nil {
		t.Fatalf("NewDefaultServer: %v", err)
	}
	if srv.Addr() != "" {
		t.Fatalf("expected empty Addr before Start, got %q", srv.Addr())
	}
	boundAddr, err := srv.Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if srv.Addr() != boundAddr.String() {
		t.Fatalf("Addr mismatch: %q vs %q", srv.Addr(), boundAddr.String())
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	conn, err := grpc.NewClient(boundAddr.String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	defer conn.Close()

	jobCli := nexusv1.NewJobServiceClient(conn)
	workerCli := nexusv1.NewWorkerServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Unknown session Heartbeat returns NotFound.
	if _, err := workerCli.Heartbeat(ctx, &nexusv1.HeartbeatRequest{WorkerId: "missing", SessionId: "nope"}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound for unknown session heartbeat, got %v", err)
	}

	regResp, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w-edge",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	if sess, err := srv.registry.GetSession("w-edge"); err != nil || sess.SessionID != domain.SessionID(regResp.GetSessionId()) {
		t.Fatalf("GetSession mismatch: sess=%+v err=%v", sess, err)
	}

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-fail-rpc",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	claim, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId:           "w-edge",
		SessionId:          regResp.GetSessionId(),
		SlotId:             "slot-1",
		ClaimId:            "claim-fail-rpc",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claim.GetAssignment() == nil {
		t.Fatalf("ClaimTask: %v", err)
	}

	rep, err := workerCli.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId:  "w-edge",
		SessionId: regResp.GetSessionId(),
		TaskId:    claim.GetAssignment().GetTaskId(),
		AttemptId: claim.GetAssignment().GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Failure{
			Failure: &nexusv1.TaskFailure{
				Code:    nexusv1.FailureCode_FAILURE_CODE_EXECUTION_ERROR,
				Message: "simulated worker failure",
			},
		},
	})
	if err != nil || !rep.GetAccepted() {
		t.Fatalf("ReportResult failure: resp=%+v err=%v", rep, err)
	}

	got, err := jobCli.GetJob(ctx, &nexusv1.GetJobRequest{JobId: sub.GetJobId()})
	if err != nil || got.GetState() != nexusv1.JobState_JOB_STATE_FAILED || got.GetFailure() == nil {
		t.Fatalf("expected failed job with failure details, got %+v err=%v", got, err)
	}
}

func TestControllerValidationAndErrorPaths(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()
	st := store.NewMemoryStoreWithLimits(store.StoreLimits{MaxJobs: 1, MaxTotalTasks: 2, MaxWorkers: 1, MaxSlotsPerWorker: 1})
	cfg := config.DefaultControllerConfig()

	if _, err := NewWorkerRegistry(nil, reg, time.Second); err == nil {
		t.Fatal("expected error for nil store")
	}
	if _, err := NewWorkerRegistry(st, nil, time.Second); err == nil {
		t.Fatal("expected error for nil registry")
	}
	if _, err := NewScheduler(nil, reg, cfg.Lease, time.Second, time.Second); err == nil {
		t.Fatal("expected error for nil store")
	}
	if _, err := NewScheduler(st, nil, cfg.Lease, time.Second, time.Second); err == nil {
		t.Fatal("expected error for nil registry")
	}
	if _, err := NewServer(cfg, nil, reg); err == nil {
		t.Fatal("expected error for nil store")
	}
	if _, err := NewServer(cfg, st, nil); err == nil {
		t.Fatal("expected error for nil registry")
	}

	_, jobCli, workerCli, cleanup := startTestServer(t, cfg, st)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Malformed JobService requests.
	if _, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{RequestId: "r1", Workload: string(workloads.CountPrimesV1)}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for nil params, got %v", err)
	}
	if _, err := jobCli.GetJob(ctx, &nexusv1.GetJobRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := jobCli.GetJob(ctx, &nexusv1.GetJobRequest{JobId: "missing"}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
	if _, err := jobCli.CancelJob(ctx, &nexusv1.CancelJobRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := jobCli.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: "missing"}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	// ResourceExhausted on MaxJobs.
	_, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "r-ok", Workload: string(workloads.CountPrimesV1), ChunkSize: 10,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 10}},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	_, err = jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "r-over", Workload: string(workloads.CountPrimesV1), ChunkSize: 10,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 10}},
	})
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted, got %v", err)
	}

	// Malformed WorkerService requests.
	if _, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := workerCli.Heartbeat(ctx, &nexusv1.HeartbeatRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := workerCli.RenewLease(ctx, &nexusv1.RenewLeaseRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := workerCli.ReportResult(ctx, &nexusv1.ReportResultRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := workerCli.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w", SessionId: "s", TaskId: "t", AttemptId: "a",
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for missing outcome, got %v", err)
	}

	// RegisterWorker idempotency & conflict over gRPC.
	r1, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w-idem",
		RegistrationId:     "reg-grpc-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     1,
	})
	if err != nil || r1.GetDeduplicated() {
		t.Fatalf("initial RegisterWorker failed: %+v err=%v", r1, err)
	}
	r2, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w-idem",
		RegistrationId:     "reg-grpc-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     1,
	})
	if err != nil || !r2.GetDeduplicated() || r2.GetSessionId() != r1.GetSessionId() {
		t.Fatalf("expected deduplicated RegisterWorker, got %+v err=%v", r2, err)
	}
	if _, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "w-idem",
		RegistrationId:     "reg-grpc-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     2,
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on conflicting registration_id, got %v", err)
	}
}

func TestControllerStatusCodesAndShutdownFallback(t *testing.T) {
	// Exercise toProtoJobState for all states.
	for _, s := range []domain.JobState{
		domain.JobStateUnspecified, domain.JobStatePending, domain.JobStateRunning,
		domain.JobStateCompleted, domain.JobStateFailed, domain.JobStateCancelled, domain.JobState(99),
	} {
		_ = toProtoJobState(s)
	}

	reg, _ := workloads.NewDefaultRegistry()
	st := store.NewMemoryStoreWithLimits(store.StoreLimits{MaxJobs: 5, MaxTotalTasks: 20, MaxWorkers: 1, MaxSlotsPerWorker: 1})
	cfg := config.DefaultControllerConfig()
	cfg.SessionTimeout = 50 * time.Millisecond
	srv, jobCli, workerCli, cleanup := startTestServer(t, cfg, st)
	defer cleanup()

	if err := srv.StartWithListener(nil); err == nil {
		t.Fatal("expected error on nil listener")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Oversized range rejected as ResourceExhausted by ValidateInput.
	if _, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-huge", Workload: string(workloads.CountPrimesV1), ChunkSize: 1000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: workloads.DefaultMaxRangeEnd + 1}},
	}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted for oversized range, got %v", err)
	}

	// Register 1 worker (hits MaxWorkers=1), second worker gets ResourceExhausted.
	r1, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1,
	})
	if err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}
	if _, err := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w2", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1,
	}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted for MaxWorkers, got %v", err)
	}

	// ClaimTask with unsupported workload -> InvalidArgument; unknown session -> NotFound.
	if _, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: r1.GetSessionId(), SlotId: "slot-1", ClaimId: "c1", SupportedWorkloads: []string{"bad"},
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if _, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "missing", SessionId: "nope", SlotId: "slot-1", ClaimId: "c1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	// Let session time out, then Heartbeat & ClaimTask return FailedPrecondition.
	time.Sleep(80 * time.Millisecond)
	if _, err := workerCli.Heartbeat(ctx, &nexusv1.HeartbeatRequest{WorkerId: "w1", SessionId: r1.GetSessionId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on timed-out Heartbeat, got %v", err)
	}
	if _, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: r1.GetSessionId(), SlotId: "slot-1", ClaimId: "c2", SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on timed-out ClaimTask, got %v", err)
	}

	// Shutdown with already-cancelled context exercises immediate Stop() fallback.
	srv2, _ := NewServer(config.DefaultControllerConfig(), store.NewMemoryStore(), reg)
	lis2, _ := net.Listen("tcp", "127.0.0.1:0")
	_ = srv2.StartWithListener(lis2)
	cCtx, cCancel := context.WithCancel(context.Background())
	cCancel()
	if err := srv2.Shutdown(cCtx); err == nil {
		t.Fatal("expected context.Canceled from Shutdown with cancelled context")
	}

	// SlotOccupied, ConflictingClaim, and CancelJob on completed job.
	rNew, _ := workerCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1,
	})
	subDone, _ := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-done-cancel", Workload: string(workloads.CountPrimesV1), ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100}},
	})
	cl1, _ := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: rNew.GetSessionId(), SlotId: "slot-1", ClaimId: "cl-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	// Conflicting claim_id -> FailedPrecondition.
	if _, err := workerCli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: rNew.GetSessionId(), SlotId: "slot-2", ClaimId: "cl-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on conflicting claim, got %v", err)
	}
	// Report result to complete job, then CancelJob -> FailedPrecondition.
	_, _ = workerCli.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w1", SessionId: rNew.GetSessionId(), TaskId: cl1.GetAssignment().GetTaskId(), AttemptId: cl1.GetAssignment().GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 25}}}},
	})
	if _, err := jobCli.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: subDone.GetJobId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition on cancelling completed job, got %v", err)
	}
}

func BenchmarkWorkerRegistryHeartbeat(b *testing.B) {
	reg, _ := workloads.NewDefaultRegistry()
	st := store.NewMemoryStore()
	wr, _ := NewWorkerRegistry(st, reg, 15*time.Second)
	sess, _, _ := wr.Register("bench-w", "bench-reg", []domain.WorkloadID{workloads.CountPrimesV1}, 4)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := wr.Heartbeat("bench-w", sess.SessionID, 4); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSchedulerClaimNoWork(b *testing.B) {
	reg, _ := workloads.NewDefaultRegistry()
	st := store.NewMemoryStore()
	wr, _ := NewWorkerRegistry(st, reg, 15*time.Second)
	sess, _, _ := wr.Register("bench-w", "bench-reg", []domain.WorkloadID{workloads.CountPrimesV1}, 1)
	sched, _ := NewScheduler(st, reg, config.DefaultLeaseConfig(), 15*time.Second, time.Second)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := sched.Claim(ClaimRequest{
			WorkerID:           "bench-w",
			SessionID:          sess.SessionID,
			SlotID:             "slot-1",
			ClaimID:            "bench-claim",
			SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		})
		if err != nil || !out.NoWork {
			b.Fatalf("unexpected claim: %+v err=%v", out, err)
		}
	}
}
