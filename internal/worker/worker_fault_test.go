package worker

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// faultInjectingWorkerService wraps a real controller.Server to inject deterministic transport faults
// (lost acks, transient Unavailable/DeadlineExceeded errors, session invalidation) over real gRPC.
type faultInjectingWorkerService struct {
	nexusv1.UnimplementedWorkerServiceServer
	inner *controller.Server
	st    *store.MemoryStore

	failRegisterTransient atomic.Int32
	dropRegisterAck       atomic.Int32
	failHeartbeatOnce     atomic.Int32
	invalidateHeartbeat   atomic.Int32
	dropClaimAck          atomic.Int32
	failRenewTransient    atomic.Int32
	dropResultAck         atomic.Int32

	sawDeduplicatedRegister atomic.Bool
	sawDeduplicatedResult   atomic.Bool
}

func (f *faultInjectingWorkerService) RegisterWorker(ctx context.Context, req *nexusv1.RegisterWorkerRequest) (*nexusv1.RegisterWorkerResponse, error) {
	if f.failRegisterTransient.Add(-1) >= 0 {
		return nil, status.Error(codes.Unavailable, "injected transient register error")
	}
	resp, err := f.inner.RegisterWorker(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.GetDeduplicated() {
		f.sawDeduplicatedRegister.Store(true)
	}
	if f.dropRegisterAck.Add(-1) >= 0 {
		return nil, status.Error(codes.Unavailable, "injected lost register ack")
	}
	return resp, nil
}

func (f *faultInjectingWorkerService) Heartbeat(ctx context.Context, req *nexusv1.HeartbeatRequest) (*nexusv1.HeartbeatResponse, error) {
	if f.failHeartbeatOnce.Add(-1) >= 0 {
		return nil, status.Error(codes.Unavailable, "injected transient heartbeat error")
	}
	if f.invalidateHeartbeat.Add(-1) >= 0 {
		if f.st != nil {
			f.st.SetClock(func() time.Time { return time.Now().Add(time.Hour) })
			f.st.ExpireLeasesAndSessions(time.Second)
			f.st.SetClock(time.Now)
		}
		return nil, status.Error(codes.FailedPrecondition, "injected session invalidated")
	}
	return f.inner.Heartbeat(ctx, req)
}

func (f *faultInjectingWorkerService) ClaimTask(ctx context.Context, req *nexusv1.ClaimTaskRequest) (*nexusv1.ClaimTaskResponse, error) {
	resp, err := f.inner.ClaimTask(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.GetAssignment() != nil && f.dropClaimAck.Add(-1) >= 0 {
		return nil, status.Error(codes.DeadlineExceeded, "injected lost claim ack")
	}
	return resp, nil
}

func (f *faultInjectingWorkerService) RenewLease(ctx context.Context, req *nexusv1.RenewLeaseRequest) (*nexusv1.RenewLeaseResponse, error) {
	if f.failRenewTransient.Add(-1) >= 0 {
		return nil, status.Error(codes.Unavailable, "injected transient renew error")
	}
	return f.inner.RenewLease(ctx, req)
}

func (f *faultInjectingWorkerService) ReportResult(ctx context.Context, req *nexusv1.ReportResultRequest) (*nexusv1.ReportResultResponse, error) {
	resp, err := f.inner.ReportResult(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.GetDuplicate() {
		f.sawDeduplicatedResult.Store(true)
	}
	if f.dropResultAck.Add(-1) >= 0 {
		return nil, status.Error(codes.Unavailable, "injected lost result ack")
	}
	return resp, nil
}

func startFaultProxyController(t *testing.T, cfg config.ControllerConfig, reg *workloads.Registry) (*faultInjectingWorkerService, string, nexusv1.JobServiceClient, func()) {
	t.Helper()
	st := store.NewMemoryStoreWithLimits(store.StoreLimits{
		MaxJobs:           cfg.MaxJobs,
		MaxTotalTasks:     cfg.MaxTotalTasks,
		MaxWorkers:        cfg.MaxWorkers,
		MaxSlotsPerWorker: cfg.MaxSlotsPerWorker,
	})
	srv, err := controller.NewServer(cfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	proxy := &faultInjectingWorkerService{inner: srv, st: st}

	gs := grpc.NewServer()
	nexusv1.RegisterJobServiceServer(gs, srv)
	nexusv1.RegisterWorkerServiceServer(gs, proxy)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = gs.Serve(lis)
	}()

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		gs.Stop()
		wg.Wait()
		t.Fatalf("grpc.NewClient: %v", err)
	}

	cleanup := func() {
		_ = conn.Close()
		gs.Stop()
		wg.Wait()
	}
	return proxy, lis.Addr().String(), nexusv1.NewJobServiceClient(conn), cleanup
}

func TestWorkerFaultInjectionLostAcksAndTransientErrors(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.HeartbeatInterval = 30 * time.Millisecond
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   150 * time.Millisecond,
		RenewalInterval: 50 * time.Millisecond,
		AttemptDeadline: 5 * time.Second,
	}

	proxy, addr, jobCli, cleanup := startFaultProxyController(t, cfg, reg)
	defer cleanup()

	proxy.failRegisterTransient.Store(1)
	proxy.dropRegisterAck.Store(1)
	proxy.failHeartbeatOnce.Store(1)
	proxy.dropClaimAck.Store(1)
	proxy.failRenewTransient.Store(1)
	proxy.dropResultAck.Store(1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wCfg := DefaultConfig("fault-w", 1)
	wCfg.ControllerAddr = addr
	wCfg.ReconnectBackoff = 20 * time.Millisecond
	w, err := New(wCfg, reg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-fault-1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	final := waitForJobTerminal(t, jobCli, sub.GetJobId(), 8*time.Second)
	if final.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED || final.GetResult().GetCountPrimes().GetPrimeCount() != 25 {
		t.Fatalf("expected completed job with 25 primes, got %+v", final)
	}
	if !proxy.sawDeduplicatedRegister.Load() {
		t.Fatal("expected deduplicated RegisterWorker retry after dropped ack")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !proxy.sawDeduplicatedResult.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !proxy.sawDeduplicatedResult.Load() {
		t.Fatal("expected deduplicated ReportResult retry after dropped ack")
	}

	cancel()
	wg.Wait()
}

func TestWorkerStopsOnLocalLeaseExpiryWhenControllerUnavailable(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	var startOnce, stopOnce sync.Once

	workerReg := workloads.NewRegistry()
	_ = workerReg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			startOnce.Do(func() { close(started) })
			<-ctx.Done()
			stopOnce.Do(func() { close(stopped) })
			return ctx.Err()
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   150 * time.Millisecond,
		RenewalInterval: 50 * time.Millisecond,
		AttemptDeadline: 30 * time.Second, // long deadline so local lease expiry (150ms) must trigger stop!
	}

	proxy, addr, jobCli, cleanup := startFaultProxyController(t, cfg, ctrlReg)
	defer cleanup()

	// Make all RenewLease calls fail transiently (simulating unreachable controller).
	proxy.failRenewTransient.Store(100)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("lease-stop-w", 1)
	wCfg.ControllerAddr = addr
	wCfg.ReconnectBackoff = 20 * time.Millisecond
	w, _ := New(wCfg, workerReg)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	if _, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-lease-stop",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for execution start")
	}

	// Worker must stop within ~300ms (well before 30s AttemptDeadline) because local lease expired!
	select {
	case <-stopped:
	case <-time.After(1 * time.Second):
		t.Fatal("worker did not stop executing when lease expired during controller unavailability")
	}

	cancel()
	wg.Wait()
}

func TestWorkerSessionInvalidationRecovery(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.HeartbeatInterval = 30 * time.Millisecond
	cfg.NoWorkRetryDelay = 20 * time.Millisecond

	proxy, addr, jobCli, cleanup := startFaultProxyController(t, cfg, reg)
	defer cleanup()

	// First heartbeat reports session invalidated -> worker must re-register and still process work.
	proxy.invalidateHeartbeat.Store(1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("re-reg-w", 1)
	wCfg.ControllerAddr = addr
	wCfg.ReconnectBackoff = 20 * time.Millisecond
	w, _ := New(wCfg, reg)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	time.Sleep(100 * time.Millisecond)

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-rereg",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	final := waitForJobTerminal(t, jobCli, sub.GetJobId(), 5*time.Second)
	if final.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected job completed after session recovery, got %s", final.GetState())
	}

	cancel()
	wg.Wait()
}

func TestWorkerHardDeadlineExceeded(t *testing.T) {
	workerReg := workloads.NewRegistry()
	_ = workerReg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   80 * time.Millisecond,
		RenewalInterval: 25 * time.Millisecond,
		AttemptDeadline: 120 * time.Millisecond,
	}
	cfg.Retry = config.RetryPolicy{
		MaxAttempts: 3,
		RetryDelays: []time.Duration{20 * time.Millisecond, 40 * time.Millisecond},
	}

	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, ctrlReg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("deadline-w", 1)
	wCfg.ControllerAddr = addr
	wCfg.ReconnectBackoff = 20 * time.Millisecond
	w, _ := New(wCfg, workerReg)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-deadline",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	final := waitForJobTerminal(t, jobCli, sub.GetJobId(), 5*time.Second)
	if final.GetState() != nexusv1.JobState_JOB_STATE_FAILED {
		t.Fatalf("expected failed job on hard deadline, got %s", final.GetState())
	}

	cancel()
	wg.Wait()
}

func TestWorkerNilRegistryAndFatalRegisterRejection(t *testing.T) {
	if _, err := New(DefaultConfig("w1", 1), nil); err == nil {
		t.Fatal("expected error for nil registry")
	}

	reg, _ := workloads.NewDefaultRegistry()
	cfg := DefaultConfig("w1", 1)
	cfg.SupportedWorkloads = nil // defaults to reg.List()
	if _, err := New(cfg, reg); err != nil {
		t.Fatalf("expected default SupportedWorkloads to succeed, got %v", err)
	}

	// Fatal registration rejection (MaxWorkers=0? No, MaxSlotsPerWorker=1 while worker requests 2 -> InvalidArgument/ResourceExhausted).
	ctrlCfg := config.DefaultControllerConfig()
	ctrlCfg.MaxSlotsPerWorker = 1
	_, addr, _, cleanup := startFaultProxyController(t, ctrlCfg, reg)
	defer cleanup()

	badCfg := DefaultConfig("too-many-slots", 2)
	badCfg.ControllerAddr = addr
	w, err := New(badCfg, reg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := w.Run(ctx); err == nil {
		t.Fatal("expected fatal error when controller rejects registration with ResourceExhausted")
	}
}

func TestWorkerClaimSessionInvalidAndPersistentClaimRetry(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond

	proxy, addr, jobCli, cleanup := startFaultProxyController(t, cfg, reg)
	defer cleanup()

	// Drop ClaimTask ack 2 times (within maxTransportRetries=2) so claimWithTransportRetry
	// succeeds on the 3rd attempt with the same claim_id!
	proxy.dropClaimAck.Store(2)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("claim-retry-w", 1)
	wCfg.ControllerAddr = addr
	wCfg.ReconnectBackoff = 15 * time.Millisecond
	w, _ := New(wCfg, reg)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	sub, _ := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-claim-retry", Workload: string(workloads.CountPrimesV1), ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100}},
	})
	final := waitForJobTerminal(t, jobCli, sub.GetJobId(), 5*time.Second)
	if final.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected completed job after claim retries, got %s", final.GetState())
	}

	cancel()
	wg.Wait()
}

func TestWorkerLeaseGuardConcurrencyAndSafety(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	// 1. Outdated timer callback cannot cancel a successfully renewed valid lease.
	var expiredCount atomic.Int32
	hardDeadline := nowFn().Add(5 * time.Second)
	g := newLeaseGuard(nowFn, nowFn(), hardDeadline, 1*time.Second, timestamppb.New(nowFn().Add(1*time.Second)), func() {
		expiredCount.Add(1)
	})
	defer g.stop()

	oldGen := uint64(1)
	advance(500 * time.Millisecond)
	if ok := g.applyRenewal(nowFn(), timestamppb.New(nowFn().Add(1*time.Second)), 1*time.Second); !ok {
		t.Fatal("expected valid renewal to succeed")
	}
	// Simulate delayed/outdated callback from generation 1 firing after renewal.
	g.fire(oldGen)
	if g.isLost() || expiredCount.Load() != 0 {
		t.Fatalf("outdated timer callback cancelled renewed lease: lost=%v expired=%d", g.isLost(), expiredCount.Load())
	}

	// 2. Delayed renewal response with past LeaseExpiresAt cannot extend local lease.
	pastExpiry := timestamppb.New(nowFn().Add(-10 * time.Millisecond))
	if ok := g.applyRenewal(nowFn(), pastExpiry, 1*time.Second); ok {
		t.Fatal("expected renewal with past server expiry to fail")
	}
	if !g.isLost() || expiredCount.Load() != 1 {
		t.Fatalf("expected ownership loss on past server expiry: lost=%v expired=%d", g.isLost(), expiredCount.Load())
	}

	// Subsequent renewal cannot revive a lost lease.
	if ok := g.applyRenewal(nowFn(), timestamppb.New(nowFn().Add(2*time.Second)), 1*time.Second); ok {
		t.Fatal("lost lease must not be revived by late renewal")
	}

	// 2b. Delayed RPC where callSentAt + leaseDuration <= now (even if serverExpiresAt looks future due to skew).
	var delayedExpired atomic.Int32
	gDelayed := newLeaseGuard(nowFn, nowFn(), nowFn().Add(10*time.Second), 1*time.Second, timestamppb.New(nowFn().Add(1*time.Second)), func() {
		delayedExpired.Add(1)
	})
	defer gDelayed.stop()
	sentAt := nowFn()
	advance(500 * time.Millisecond)
	if ok := gDelayed.applyRenewal(sentAt.Add(-600*time.Millisecond), timestamppb.New(nowFn().Add(1*time.Second)), 1*time.Second); ok {
		t.Fatal("expected renewal with stale callSentAt to fail")
	}
	if !gDelayed.isLost() || delayedExpired.Load() != 1 {
		t.Fatalf("expected ownership loss on stale callSentAt: lost=%v expired=%d", gDelayed.isLost(), delayedExpired.Load())
	}

	// 3. Initial assignment with expired LeaseExpiresAt must not extend locally.
	var initExpired atomic.Int32
	gExpiredInit := newLeaseGuard(nowFn, nowFn(), nowFn().Add(5*time.Second), 1*time.Second, timestamppb.New(nowFn().Add(-1*time.Millisecond)), func() {
		initExpired.Add(1)
	})
	defer gExpiredInit.stop()
	if !gExpiredInit.isLost() || initExpired.Load() != 1 {
		t.Fatalf("expected immediate loss for expired initial assignment: lost=%v expired=%d", gExpiredInit.isLost(), initExpired.Load())
	}

	// 4. Short remaining lease duration never alters authoritative hardDeadline; subsequent renewal can still extend.
	var shortLeaseExpired atomic.Int32
	hdShort := nowFn().Add(5 * time.Second)
	gShort := newLeaseGuard(nowFn, nowFn(), hdShort, 1*time.Second, timestamppb.New(nowFn().Add(1*time.Second)), func() {
		shortLeaseExpired.Add(1)
	})
	defer gShort.stop()
	if ok := gShort.applyRenewal(nowFn(), timestamppb.New(nowFn().Add(10*time.Millisecond)), 1*time.Second); !ok {
		t.Fatal("expected short-lease renewal to succeed")
	}
	gShort.mu.Lock()
	gotHD := gShort.hardDeadline
	gShort.mu.Unlock()
	if !gotHD.Equal(hdShort) {
		t.Fatalf("short lease renewal mutated hardDeadline: got %v, want %v", gotHD, hdShort)
	}
	if ok := gShort.applyRenewal(nowFn(), timestamppb.New(nowFn().Add(1*time.Second)), 1*time.Second); !ok {
		t.Fatal("expected subsequent renewal to extend up to leaseDuration")
	}
	if shortLeaseExpired.Load() != 0 {
		t.Fatalf("unexpected expiration during valid renewals: %d", shortLeaseExpired.Load())
	}

	// 5. Hard attempt deadline remains enforced and caps renewed expiry.
	var deadlineExpired atomic.Int32
	hd := nowFn().Add(1500 * time.Millisecond)
	gHD := newLeaseGuard(nowFn, nowFn(), hd, 1*time.Second, timestamppb.New(nowFn().Add(1*time.Second)), func() {
		deadlineExpired.Add(1)
	})
	defer gHD.stop()
	advance(800 * time.Millisecond)
	// Server returns expiry 2s from now (past hardDeadline); must cap at hardDeadline.
	if ok := gHD.applyRenewal(nowFn(), timestamppb.New(nowFn().Add(2*time.Second)), 1*time.Second); !ok {
		t.Fatal("expected renewal before hard deadline to succeed")
	}
	gHD.mu.Lock()
	cappedExp := gHD.expiresAt
	gHD.mu.Unlock()
	if !cappedExp.Equal(hd) {
		t.Fatalf("expected renewed expiry capped at hardDeadline %v, got %v", hd, cappedExp)
	}
	advance(700 * time.Millisecond) // now == hardDeadline
	if !gHD.isExpired() {
		t.Fatal("expected isExpired() true at hardDeadline")
	}
	if ok := gHD.applyRenewal(nowFn(), timestamppb.New(nowFn().Add(1*time.Second)), 1*time.Second); ok {
		t.Fatal("expected renewal at hardDeadline to fail")
	}
	if gHD.isLost() || deadlineExpired.Load() != 1 {
		t.Fatalf("expected hardDeadline cancellation without mid-lease loss: lost=%v expired=%d", gHD.isLost(), deadlineExpired.Load())
	}

	// 6. Concurrent fire/applyRenewal/stop stress test: no data race or panic.
	gRace := newLeaseGuard(time.Now, time.Now(), time.Now().Add(5*time.Second), 50*time.Millisecond, timestamppb.New(time.Now().Add(50*time.Millisecond)), func() {})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				gRace.applyRenewal(time.Now(), timestamppb.New(time.Now().Add(50*time.Millisecond)), 50*time.Millisecond)
				gRace.fire(uint64(j + 1))
				_ = gRace.isExpired()
				_ = gRace.isLost()
			}
		}(i)
	}
	wg.Wait()
	gRace.stop()
}

func TestWorkerRepeatedSuccessfulRenewalsDoNotCancel(t *testing.T) {
	reg := workloads.NewRegistry()
	var renewObserved atomic.Bool
	_ = reg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			// Sleep across ~5 renewal intervals (lease=90ms, renewalInterval=30ms, sleep=220ms).
			// Without repeated successful renewals, the 90ms lease would expire.
			select {
			case <-time.After(220 * time.Millisecond):
				renewObserved.Store(true)
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 15 * time.Millisecond
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   90 * time.Millisecond,
		RenewalInterval: 30 * time.Millisecond,
		AttemptDeadline: 3 * time.Second,
	}

	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, ctrlReg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("repeat-renew-w", 1)
	wCfg.ControllerAddr = addr
	wCfg.ReconnectBackoff = 15 * time.Millisecond
	w, err := New(wCfg, reg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-repeat-renew",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	final := waitForJobTerminal(t, jobCli, sub.GetJobId(), 5*time.Second)
	if final.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED || final.GetResult().GetCountPrimes().GetPrimeCount() != 25 {
		t.Fatalf("expected completed job with 25 primes after repeated renewals, got %+v", final)
	}
	if !renewObserved.Load() {
		t.Fatal("expected workload to complete after multiple lease renewals without cancellation")
	}

	cancel()
	wg.Wait()
}

func TestWorkerClockSkewAndDelayedResponses(t *testing.T) {
	var mu sync.Mutex
	workerNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return workerNow
	}
	advance := func(d time.Duration) {
		mu.Lock()
		workerNow = workerNow.Add(d)
		mu.Unlock()
	}

	// 1. Delayed ClaimTask response: sent at T=0 with lease=1s, arrives at T=1.2s -> must fail closed immediately.
	claimSentAt := nowFn()
	advance(1200 * time.Millisecond)
	var delayedClaimExpired atomic.Int32
	gDelayedClaim := newLeaseGuard(
		nowFn,
		claimSentAt,
		claimSentAt.Add(10*time.Second),
		1*time.Second,
		timestamppb.New(nowFn().Add(2*time.Second)),
		func() { delayedClaimExpired.Add(1) },
	)
	defer gDelayedClaim.stop()
	if !gDelayedClaim.isLost() || delayedClaimExpired.Load() != 1 {
		t.Fatalf("expected delayed ClaimTask response to fail closed: lost=%v expired=%d", gDelayedClaim.isLost(), delayedClaimExpired.Load())
	}

	// 2. Worker clock behind controller (e.g. controller +5s): capped by claimSentAt + leaseDuration.
	claimSentBehind := nowFn()
	controllerBehindExp := timestamppb.New(claimSentBehind.Add(5*time.Second + 1*time.Second))
	gBehind := newLeaseGuard(
		nowFn,
		claimSentBehind,
		claimSentBehind.Add(10*time.Second),
		1*time.Second,
		controllerBehindExp,
		func() {},
	)
	defer gBehind.stop()
	gBehind.mu.Lock()
	behindExp := gBehind.expiresAt
	gBehind.mu.Unlock()
	if behindExp.After(claimSentBehind.Add(1 * time.Second)) {
		t.Fatalf("worker clock behind controller extended lease beyond claimSentAt+leaseDuration: got %v, max %v", behindExp, claimSentBehind.Add(1*time.Second))
	}

	// 3. Worker clock ahead of controller (e.g. controller -5s): serverExpiresAt <= workerNow -> fails safely.
	var aheadExpired atomic.Int32
	claimSentAhead := nowFn()
	controllerAheadExp := timestamppb.New(claimSentAhead.Add(-5*time.Second + 1*time.Second))
	gAhead := newLeaseGuard(
		nowFn,
		claimSentAhead,
		claimSentAhead.Add(10*time.Second),
		1*time.Second,
		controllerAheadExp,
		func() { aheadExpired.Add(1) },
	)
	defer gAhead.stop()
	if !gAhead.isLost() || aheadExpired.Load() != 1 {
		t.Fatalf("expected worker clock ahead of controller to fail safely: lost=%v expired=%d", gAhead.isLost(), aheadExpired.Load())
	}

	// 4. Missing or invalid server LeaseExpiresAt must fail closed (no unsafe fallback).
	var nilInitExpired atomic.Int32
	gNilInit := newLeaseGuard(nowFn, nowFn(), nowFn().Add(5*time.Second), 1*time.Second, nil, func() {
		nilInitExpired.Add(1)
	})
	defer gNilInit.stop()
	if !gNilInit.isLost() || nilInitExpired.Load() != 1 {
		t.Fatalf("expected nil initial LeaseExpiresAt to fail closed: lost=%v expired=%d", gNilInit.isLost(), nilInitExpired.Load())
	}

	var nilRenewExpired atomic.Int32
	gNilRenew := newLeaseGuard(nowFn, nowFn(), nowFn().Add(5*time.Second), 1*time.Second, timestamppb.New(nowFn().Add(1*time.Second)), func() {
		nilRenewExpired.Add(1)
	})
	defer gNilRenew.stop()
	if ok := gNilRenew.applyRenewal(nowFn(), nil, 1*time.Second); ok {
		t.Fatal("expected nil renewal LeaseExpiresAt to fail closed")
	}
	if !gNilRenew.isLost() || nilRenewExpired.Load() != 1 {
		t.Fatalf("expected loss on nil renewal LeaseExpiresAt: lost=%v expired=%d", gNilRenew.isLost(), nilRenewExpired.Load())
	}
}
