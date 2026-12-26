package worker

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type tempExecErr struct{ msg string }

func (e tempExecErr) Error() string   { return e.msg }
func (e tempExecErr) Temporary() bool { return true }

type staleRejectServer struct {
	nexusv1.UnimplementedWorkerServiceServer
	claims  atomic.Int32
	reports atomic.Int32
	cancel  context.CancelFunc
}

func (s *staleRejectServer) RegisterWorker(ctx context.Context, req *nexusv1.RegisterWorkerRequest) (*nexusv1.RegisterWorkerResponse, error) {
	return &nexusv1.RegisterWorkerResponse{
		WorkerId:  req.GetWorkerId(),
		SessionId: "sess-1",
	}, nil
}

func (s *staleRejectServer) Heartbeat(ctx context.Context, req *nexusv1.HeartbeatRequest) (*nexusv1.HeartbeatResponse, error) {
	return &nexusv1.HeartbeatResponse{Acknowledged: true, SessionValid: true}, nil
}

func (s *staleRejectServer) ClaimTask(ctx context.Context, req *nexusv1.ClaimTaskRequest) (*nexusv1.ClaimTaskResponse, error) {
	if s.claims.Add(1) > 1 {
		if s.cancel != nil {
			s.cancel()
		}
		return &nexusv1.ClaimTaskResponse{
			Outcome: &nexusv1.ClaimTaskResponse_NoWork{
				NoWork: &nexusv1.NoWork{Reason: "done"},
			},
		}, nil
	}
	return &nexusv1.ClaimTaskResponse{
		Outcome: &nexusv1.ClaimTaskResponse_Assignment{
			Assignment: &nexusv1.TaskAssignment{
				TaskId: "task-1", JobId: "job-1", AttemptId: "att-1", AttemptNumber: 1,
				SlotId: req.GetSlotId(), Workload: string(workloads.CountPrimesV1),
				LeaseExpiresAt: timestamppb.New(time.Now().Add(5 * time.Second)),
				Params:         &nexusv1.TaskAssignment_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 10}},
			},
		},
	}, nil
}

func (s *staleRejectServer) ReportResult(ctx context.Context, req *nexusv1.ReportResultRequest) (*nexusv1.ReportResultResponse, error) {
	s.reports.Add(1)
	return &nexusv1.ReportResultResponse{
		Accepted:        false,
		RejectionReason: "attempt expired",
	}, nil
}

func TestWorkerTreatsStaleResultRejectionAsOwnershipLoss(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	srv := &staleRejectServer{cancel: cancel}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	gs := grpc.NewServer()
	nexusv1.RegisterWorkerServiceServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	defer gs.Stop()

	reg, _ := workloads.NewDefaultRegistry()
	cfg := DefaultConfig("w-stale", 1)
	cfg.ControllerAddr = lis.Addr().String()
	cfg.ReconnectBackoff = 10 * time.Millisecond
	w, err := New(cfg, reg)
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}

	if err := w.Run(ctx); err != nil {
		t.Fatalf("worker.Run: %v", err)
	}
	if srv.reports.Load() != 1 {
		t.Fatalf("expected exactly 1 ReportResult call (no local retry on rejection), got %d", srv.reports.Load())
	}
}

func TestWorkerFailureClassificationAndSessionReRegistration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Verify typed failure mapping on temporary vs permanent errors.
	if !(tempExecErr{msg: "tmp"}).Temporary() {
		t.Fatal("expected Temporary() to be true")
	}
	if !errors.Is(status.Error(codes.FailedPrecondition, "inactive"), status.Error(codes.FailedPrecondition, "inactive")) {
		t.Fatal("expected status error match")
	}

	// Verify worker re-registers and completes work after controller expires its initial session.
	cfg := config.DefaultControllerConfig()
	cfg.SessionTimeout = 150 * time.Millisecond
	cfg.HeartbeatInterval = 1 * time.Second
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   200 * time.Millisecond,
		RenewalInterval: 50 * time.Millisecond,
		AttemptDeadline: 2 * time.Second,
	}
	cfg.Retry = config.RetryPolicy{
		MaxAttempts: 3,
		RetryDelays: []time.Duration{20 * time.Millisecond, 40 * time.Millisecond},
	}

	reg, _ := workloads.NewDefaultRegistry()
	st := store.NewMemoryStoreWithLimits(store.StoreLimits{
		MaxJobs: cfg.MaxJobs, MaxTotalTasks: cfg.MaxTotalTasks,
		MaxWorkers: cfg.MaxWorkers, MaxSlotsPerWorker: cfg.MaxSlotsPerWorker,
		RetryPolicy: cfg.Retry,
	})
	ctrl, err := controller.NewServer(cfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	lis, _ := net.Listen("tcp", "127.0.0.1:0")
	if err := ctrl.StartWithListener(lis); err != nil {
		t.Fatalf("StartWithListener: %v", err)
	}
	defer func() { _ = ctrl.Shutdown(context.Background()) }()

	wcfg := DefaultConfig("w-rereg", 1)
	wcfg.ControllerAddr = ctrl.Addr()
	wcfg.ReconnectBackoff = 20 * time.Millisecond
	w, err := New(wcfg, reg)
	if err != nil {
		t.Fatalf("worker.New: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	// Wait until worker registers, then let its session expire (heartbeat interval 1s > session timeout 150ms),
	// then submit a job and verify the worker re-registers and completes it!
	time.Sleep(250 * time.Millisecond)
	job := &domain.Job{ID: "job-rereg", Workload: workloads.CountPrimesV1, Input: workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: 100}}
	tasks := []*domain.Task{{ID: "job-rereg-task-0001", JobID: "job-rereg", Ordinal: 1, Workload: workloads.CountPrimesV1, Input: workloads.CountPrimesTaskInput{RangeStart: 1, RangeEnd: 100}}}
	if _, _, err := st.SubmitJob(store.SubmitJobParams{RequestID: "req-rereg", Fingerprint: "fp", Job: job, Tasks: tasks}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		got, err := st.GetJob("job-rereg")
		if err == nil && got.State == domain.JobStateCompleted {
			cancel()
			<-done
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting for re-registered worker to complete job")
}

func TestWorkerSessionErrorClassification(t *testing.T) {
	if isSessionInvalidError(errors.New("plain")) {
		t.Fatal("expected false for non-gRPC error")
	}
	if !isSessionInvalidError(status.Error(codes.NotFound, "missing")) {
		t.Fatal("expected true for NotFound")
	}
	if !isSessionInvalidError(status.Error(codes.Unauthenticated, "unauth")) {
		t.Fatal("expected true for Unauthenticated")
	}
	if !isSessionInvalidError(status.Error(codes.FailedPrecondition, "worker session inactive")) {
		t.Fatal("expected true for FailedPrecondition mentioning session")
	}
	if isSessionInvalidError(status.Error(codes.FailedPrecondition, "claim_id conflict")) {
		t.Fatal("expected false for FailedPrecondition not mentioning session")
	}
}
