package worker

import (
	"context"
	"errors"
	"net"
	"sync"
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
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type recordingWorkerServer struct {
	nexusv1.UnimplementedWorkerServiceServer
	inner *controller.Server

	mu         sync.Mutex
	regIDs     []string
	failBefore int
}

func (r *recordingWorkerServer) RegisterWorker(ctx context.Context, req *nexusv1.RegisterWorkerRequest) (*nexusv1.RegisterWorkerResponse, error) {
	r.mu.Lock()
	r.regIDs = append(r.regIDs, req.GetRegistrationId())
	shouldFail := len(r.regIDs) <= r.failBefore
	r.mu.Unlock()

	if shouldFail {
		return nil, status.Error(codes.Unavailable, "transient register error")
	}
	return r.inner.RegisterWorker(ctx, req)
}

func (r *recordingWorkerServer) Heartbeat(ctx context.Context, req *nexusv1.HeartbeatRequest) (*nexusv1.HeartbeatResponse, error) {
	return r.inner.Heartbeat(ctx, req)
}

func (r *recordingWorkerServer) ClaimTask(ctx context.Context, req *nexusv1.ClaimTaskRequest) (*nexusv1.ClaimTaskResponse, error) {
	return r.inner.ClaimTask(ctx, req)
}

func (r *recordingWorkerServer) RenewLease(ctx context.Context, req *nexusv1.RenewLeaseRequest) (*nexusv1.RenewLeaseResponse, error) {
	return r.inner.RenewLease(ctx, req)
}

func (r *recordingWorkerServer) ReportResult(ctx context.Context, req *nexusv1.ReportResultRequest) (*nexusv1.ReportResultResponse, error) {
	return r.inner.ReportResult(ctx, req)
}

func (r *recordingWorkerServer) snapshotRegIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.regIDs))
	copy(out, r.regIDs)
	return out
}

func TestNewInstanceIDFailsClosedOnRandError(t *testing.T) {
	failRead := func([]byte) (int, error) {
		return 0, errors.New("entropy unavailable")
	}
	shortRead := func(b []byte) (int, error) {
		return len(b) - 1, nil
	}

	if _, err := newInstanceID(nil); err == nil {
		t.Fatal("expected error when randRead is nil")
	}
	if _, err := newInstanceID(failRead); err == nil {
		t.Fatal("expected error when randRead fails")
	}
	if _, err := newInstanceID(shortRead); err == nil {
		t.Fatal("expected error on short random read")
	}

	id1, err := newInstanceID(func(b []byte) (int, error) {
		for i := range b {
			b[i] = byte(i + 1)
		}
		return len(b), nil
	})
	if err != nil {
		t.Fatalf("unexpected error on valid random read: %v", err)
	}
	if len(id1) != 32 {
		t.Fatalf("expected 32-char hex instance ID, got %q", id1)
	}
}

func TestWorkerInstanceRegistrationIDsAndRetryPreservation(t *testing.T) {
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	st := store.NewMemoryStore()
	ctrlCfg := config.DefaultControllerConfig()
	ctrlSrv, err := controller.NewServer(ctrlCfg, st, reg)
	if err != nil {
		t.Fatalf("controller.NewServer: %v", err)
	}

	rec := &recordingWorkerServer{inner: ctrlSrv, failBefore: 2}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	grpcSrv := grpc.NewServer()
	nexusv1.RegisterWorkerServiceServer(grpcSrv, rec)
	go func() { _ = grpcSrv.Serve(lis) }()
	t.Cleanup(grpcSrv.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	defer func() { _ = conn.Close() }()
	client := nexusv1.NewWorkerServiceClient(conn)

	cfg := DefaultConfig("worker-shared-id", 1)
	cfg.ControllerAddr = lis.Addr().String()
	cfg.ReconnectBackoff = 10 * time.Millisecond

	w1, err := New(cfg, reg)
	if err != nil {
		t.Fatalf("New w1: %v", err)
	}
	w2, err := New(cfg, reg)
	if err != nil {
		t.Fatalf("New w2: %v", err)
	}
	if w1.instanceID == w2.instanceID {
		t.Fatalf("expected distinct instanceIDs for independent workers, both got %q", w1.instanceID)
	}

	// w1 experiences 2 transient Unavailable errors before succeeding on attempt 3.
	resp1, err := w1.registerWithRetry(context.Background(), client)
	if err != nil {
		t.Fatalf("w1.registerWithRetry: %v", err)
	}
	if resp1.GetSessionId() == "" {
		t.Fatal("expected non-empty session_id for w1")
	}

	ids := rec.snapshotRegIDs()
	if len(ids) != 3 {
		t.Fatalf("expected 3 RegisterWorker attempts for w1 (2 retries + 1 success), got %d: %v", len(ids), ids)
	}
	if ids[0] == "" || ids[0] != ids[1] || ids[1] != ids[2] {
		t.Fatalf("expected identical RegistrationId across transport retries, got %v", ids)
	}

	// Expire w1's session, then register w2 with the same WorkerID.
	st.SetClock(func() time.Time { return time.Now().Add(time.Hour) })
	st.ExpireLeasesAndSessions(time.Second)
	st.SetClock(time.Now)

	resp2, err := w2.registerWithRetry(context.Background(), client)
	if err != nil {
		t.Fatalf("w2.registerWithRetry after w1 expiry: %v", err)
	}
	if resp2.GetSessionId() == "" || resp2.GetSessionId() == resp1.GetSessionId() {
		t.Fatalf("expected new session_id for restarted w2, got %q (old=%q)", resp2.GetSessionId(), resp1.GetSessionId())
	}

	allIDs := rec.snapshotRegIDs()
	if len(allIDs) != 4 {
		t.Fatalf("expected 4 total RegisterWorker calls, got %d", len(allIDs))
	}
	if allIDs[3] == allIDs[0] {
		t.Fatalf("expected restarted worker w2 to use a different RegistrationId from w1, both got %q", allIDs[3])
	}

	// Replaying w1's old RegistrationId must be rejected and must not revoke w2's active session.
	_, err = client.RegisterWorker(context.Background(), &nexusv1.RegisterWorkerRequest{
		WorkerId:           string(cfg.WorkerID),
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     1,
		RegistrationId:     ids[0],
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition when replaying expired registration_id %q, got %v", ids[0], err)
	}

	// w2's session must remain active and able to claim & complete a task.
	subResp, err := ctrlSrv.SubmitJob(context.Background(), &nexusv1.SubmitJobRequest{
		RequestId: "restart-regression-job",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}
	claimResp, err := client.ClaimTask(context.Background(), &nexusv1.ClaimTaskRequest{
		WorkerId:           string(cfg.WorkerID),
		SessionId:          resp2.GetSessionId(),
		SlotId:             "slot-0",
		ClaimId:            "claim-after-replay",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil {
		t.Fatalf("ClaimTask on newer session after old reg replay: %v", err)
	}
	assign := claimResp.GetAssignment()
	if assign == nil {
		t.Fatal("expected w2 to claim task after old registration_id replay")
	}

	repResp, err := client.ReportResult(context.Background(), &nexusv1.ReportResultRequest{
		WorkerId:  string(cfg.WorkerID),
		SessionId: resp2.GetSessionId(),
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
	if err != nil || !repResp.GetAccepted() {
		t.Fatalf("ReportResult on restarted worker failed: accepted=%v err=%v", repResp.GetAccepted(), err)
	}

	jobResp, err := ctrlSrv.GetJob(context.Background(), &nexusv1.GetJobRequest{JobId: subResp.GetJobId()})
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if jobResp.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected JOB_STATE_COMPLETED, got %v", jobResp.GetState())
	}
	if got := jobResp.GetResult().GetCountPrimes().GetPrimeCount(); got != 25 {
		t.Fatalf("expected prime count 25, got %d", got)
	}
	_ = domain.WorkerID("")
}
