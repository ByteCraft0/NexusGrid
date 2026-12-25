package worker

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"sync"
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
	"google.golang.org/grpc/credentials/insecure"
)

type barrierWorkload struct {
	inner     *workloads.CountPrimesWorkload
	onExecute func(ctx context.Context) error
}

func (b *barrierWorkload) ID() domain.WorkloadID { return b.inner.ID() }
func (b *barrierWorkload) Version() string       { return b.inner.Version() }
func (b *barrierWorkload) ValidateInput(in domain.WorkloadInput) error {
	return b.inner.ValidateInput(in)
}
func (b *barrierWorkload) Partition(jobID domain.JobID, in domain.WorkloadInput) ([]workloads.PartitionedTask, error) {
	return b.inner.Partition(jobID, in)
}
func (b *barrierWorkload) ValidateResult(in domain.TaskInput, res domain.TaskResult) error {
	return b.inner.ValidateResult(in, res)
}
func (b *barrierWorkload) Aggregate(results []domain.TaskResult) (domain.JobResult, error) {
	return b.inner.Aggregate(results)
}
func (b *barrierWorkload) Execute(ctx context.Context, in domain.TaskInput) (domain.TaskResult, error) {
	if b.onExecute != nil {
		if err := b.onExecute(ctx); err != nil {
			return nil, err
		}
	}
	return b.inner.Execute(ctx, in)
}

func startControllerForWorkerTest(t testing.TB, cfg config.ControllerConfig, reg *workloads.Registry) (*controller.Server, string, nexusv1.JobServiceClient, func()) {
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
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		t.Fatalf("StartWithListener: %v", err)
	}
	addr := lis.Addr().String()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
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
	return srv, addr, nexusv1.NewJobServiceClient(conn), cleanup
}

func waitForJobTerminal(t testing.TB, cli nexusv1.JobServiceClient, jobID string, timeout time.Duration) *nexusv1.GetJobResponse {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		resp, err := cli.GetJob(ctx, &nexusv1.GetJobRequest{JobId: jobID, SummaryOnly: true})
		cancel()
		if err == nil {
			s := resp.GetState()
			if s == nexusv1.JobState_JOB_STATE_COMPLETED || s == nexusv1.JobState_JOB_STATE_FAILED || s == nexusv1.JobState_JOB_STATE_CANCELLED {
				return resp
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	lastResp, _ := cli.GetJob(context.Background(), &nexusv1.GetJobRequest{JobId: jobID})
	t.Fatalf("timed out waiting for job %s (last=%+v)", jobID, lastResp)
	return nil
}

func TestWorkerConfigValidation(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()

	cases := []struct {
		name string
		cfg  Config
	}{
		{"non-loopback controller", Config{ControllerAddr: "0.0.0.0:9090", WorkerID: "w1", Slots: 1}},
		{"empty worker id", Config{ControllerAddr: "127.0.0.1:9090", WorkerID: "", Slots: 1}},
		{"zero slots", Config{ControllerAddr: "127.0.0.1:9090", WorkerID: "w1", Slots: 0}},
		{"excess slots", Config{ControllerAddr: "127.0.0.1:9090", WorkerID: "w1", Slots: config.DefaultMaxSlotsPerWorker + 1}},
		{"unsupported workload", Config{ControllerAddr: "127.0.0.1:9090", WorkerID: "w1", Slots: 1, SupportedWorkloads: []domain.WorkloadID{"nope"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.cfg, reg); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}

func TestDistributedPrimeCountingWithBarrierOverlap(t *testing.T) {
	// Barrier proves two independent workers simultaneously execute distinct tasks.
	var inFlight atomic.Int32
	var maxObserved atomic.Int32
	barrierReady := make(chan struct{})
	var barrierOnce sync.Once

	workerReg := workloads.NewRegistry()
	_ = workerReg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			cur := inFlight.Add(1)
			defer inFlight.Add(-1)
			for {
				prev := maxObserved.Load()
				if cur <= prev || maxObserved.CompareAndSwap(prev, cur) {
					break
				}
			}
			if cur >= 2 {
				barrierOnce.Do(func() { close(barrierReady) })
			}
			select {
			case <-barrierReady:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, ctrlReg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for _, wid := range []domain.WorkerID{"worker-a", "worker-b"} {
		wCfg := DefaultConfig(wid, 1)
		wCfg.ControllerAddr = addr
		wCfg.ReconnectBackoff = 20 * time.Millisecond
		w, err := New(wCfg, workerReg)
		if err != nil {
			t.Fatalf("New worker %s: %v", wid, err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = w.Run(ctx)
		}()
	}

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-primes-100k",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 25000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	final := waitForJobTerminal(t, jobCli, sub.GetJobId(), 8*time.Second)
	if final.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
		t.Fatalf("expected completed, got %s (%+v)", final.GetState(), final.GetFailure())
	}
	if got := final.GetResult().GetCountPrimes().GetPrimeCount(); got != 9592 {
		t.Fatalf("prime_count = %d, want 9592", got)
	}
	if maxObserved.Load() < 2 {
		t.Fatalf("expected >= 2 concurrent executions across workers, observed %d", maxObserved.Load())
	}

	cancel()
	wg.Wait()
}

func TestWorkerMultiSlotOverlapAndJobIsolation(t *testing.T) {
	var inFlight atomic.Int32
	barrierReady := make(chan struct{})
	var barrierOnce sync.Once

	workerReg := workloads.NewRegistry()
	_ = workerReg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			if inFlight.Add(1) >= 2 {
				barrierOnce.Do(func() { close(barrierReady) })
			}
			defer inFlight.Add(-1)
			select {
			case <-barrierReady:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, ctrlReg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Single worker with 2 concurrent slots.
	wCfg := DefaultConfig("multi-slot-worker", 2)
	wCfg.ControllerAddr = addr
	w, err := New(wCfg, workerReg)
	if err != nil {
		t.Fatalf("New worker: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	// Submit two concurrent jobs and verify both complete with isolated results.
	j1, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-iso-1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 50,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob 1: %v", err)
	}
	j2, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-iso-2",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 200},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob 2: %v", err)
	}

	r1 := waitForJobTerminal(t, jobCli, j1.GetJobId(), 8*time.Second)
	r2 := waitForJobTerminal(t, jobCli, j2.GetJobId(), 8*time.Second)
	if r1.GetResult().GetCountPrimes().GetPrimeCount() != 25 {
		t.Fatalf("job1 primes = %d, want 25", r1.GetResult().GetCountPrimes().GetPrimeCount())
	}
	if r2.GetResult().GetCountPrimes().GetPrimeCount() != 46 {
		t.Fatalf("job2 primes = %d, want 46", r2.GetResult().GetCountPrimes().GetPrimeCount())
	}

	cancel()
	wg.Wait()
}

func TestWorkerLeaseRenewalAndCancellationStop(t *testing.T) {
	started := make(chan struct{})
	cancelledObserved := make(chan struct{})
	var startedOnce, cancelOnce sync.Once

	workerReg := workloads.NewRegistry()
	_ = workerReg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			startedOnce.Do(func() { close(started) })
			<-ctx.Done()
			cancelOnce.Do(func() { close(cancelledObserved) })
			return ctx.Err()
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.Lease = config.LeaseConfig{
		LeaseDuration:   150 * time.Millisecond,
		RenewalInterval: 50 * time.Millisecond,
		AttemptDeadline: 5 * time.Second,
	}
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, ctrlReg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wCfg := DefaultConfig("cancel-worker", 1)
	wCfg.ControllerAddr = addr
	w, _ := New(wCfg, workerReg)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-cancel",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100},
		},
	})
	if err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for worker to start task")
	}

	// Wait long enough for at least one lease renewal to succeed before cancelling.
	time.Sleep(180 * time.Millisecond)

	if _, err := jobCli.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: sub.GetJobId(), Reason: "abort"}); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}

	select {
	case <-cancelledObserved:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop executing after job cancellation / lease loss")
	}

	cancel()
	wg.Wait()
}

func TestWorkerGracefulShutdownWhenControllerUnavailable(t *testing.T) {
	baseGoroutines := runtime.NumGoroutine()
	reg, _ := workloads.NewDefaultRegistry()

	// Pick an unused loopback port.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	unusedAddr := lis.Addr().String()
	_ = lis.Close()

	wCfg := DefaultConfig("offline-worker", 2)
	wCfg.ControllerAddr = unusedAddr
	wCfg.CallTimeout = 100 * time.Millisecond
	wCfg.ReconnectBackoff = 50 * time.Millisecond
	w, err := New(wCfg, reg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := w.Run(ctx); err != nil {
		t.Fatalf("expected nil on graceful shutdown, got %v", err)
	}

	// Allow gRPC client background goroutines a moment to settle.
	time.Sleep(100 * time.Millisecond)
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+4 {
		t.Fatalf("potential goroutine leak: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}

func TestWorkerReportsExecutionFailure(t *testing.T) {
	workerReg := workloads.NewRegistry()
	_ = workerReg.Register(&barrierWorkload{
		inner: workloads.NewCountPrimesWorkload(workloads.DefaultCountPrimesLimits()),
		onExecute: func(ctx context.Context) error {
			return fmt.Errorf("simulated execution error")
		},
	})

	ctrlReg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, ctrlReg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("fail-worker", 1)
	wCfg.ControllerAddr = addr
	w, _ := New(wCfg, workerReg)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = w.Run(ctx)
	}()

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-worker-fail",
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
	if final.GetState() != nexusv1.JobState_JOB_STATE_FAILED || final.GetFailure() == nil {
		t.Fatalf("expected failed job, got %+v", final)
	}

	cancel()
	wg.Wait()
}

func TestWorkerHeartbeatAndSessionRecovery(t *testing.T) {
	reg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.HeartbeatInterval = 30 * time.Millisecond
	cfg.SessionTimeout = 10 * time.Second
	cfg.NoWorkRetryDelay = 20 * time.Millisecond
	_, addr, jobCli, cleanup := startControllerForWorkerTest(t, cfg, reg)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wCfg := DefaultConfig("hb-worker", 1)
	wCfg.ControllerAddr = addr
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

	// Let a couple of heartbeats fire before submitting work.
	time.Sleep(80 * time.Millisecond)

	sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-hb",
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
		t.Fatalf("unexpected result: %+v", final)
	}

	cancel()
	wg.Wait()
}

func benchmarkWorkersEndToEnd(b *testing.B, numWorkers int) {
	reg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 10 * time.Millisecond
	cfg.MaxJobs = b.N + 10
	cfg.MaxTotalTasks = (b.N + 10) * 4
	_, addr, jobCli, cleanup := startControllerForWorkerTest(b, cfg, reg)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for i := 0; i < numWorkers; i++ {
		wCfg := DefaultConfig(domain.WorkerID(fmt.Sprintf("bench-w-%d", i)), 1)
		wCfg.ControllerAddr = addr
		wCfg.ReconnectBackoff = 10 * time.Millisecond
		w, _ := New(wCfg, reg)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = w.Run(ctx)
		}()
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
			RequestId: fmt.Sprintf("bench-req-%d-%d", numWorkers, i),
			Workload:  string(workloads.CountPrimesV1),
			ChunkSize: 2500,
			Params: &nexusv1.SubmitJobRequest_CountPrimes{
				CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 10000},
			},
		})
		if err != nil {
			b.Fatal(err)
		}
		res := waitForJobTerminal(b, jobCli, sub.GetJobId(), 10*time.Second)
		if res.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
			b.Fatalf("unexpected state: %s", res.GetState())
		}
	}
	b.StopTimer()
	cancel()
	wg.Wait()
}

func BenchmarkEndToEnd1Worker(b *testing.B)  { benchmarkWorkersEndToEnd(b, 1) }
func BenchmarkEndToEnd2Workers(b *testing.B) { benchmarkWorkersEndToEnd(b, 2) }
func BenchmarkEndToEnd4Workers(b *testing.B) { benchmarkWorkersEndToEnd(b, 4) }

func benchmarkWorkersLarge(b *testing.B, numWorkers int) {
	reg, _ := workloads.NewDefaultRegistry()
	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 10 * time.Millisecond
	cfg.MaxJobs = b.N + 10
	cfg.MaxTotalTasks = (b.N + 10) * 8
	_, addr, jobCli, cleanup := startControllerForWorkerTest(b, cfg, reg)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for i := 0; i < numWorkers; i++ {
		wCfg := DefaultConfig(domain.WorkerID(fmt.Sprintf("bench-lg-w-%d", i)), 1)
		wCfg.ControllerAddr = addr
		wCfg.ReconnectBackoff = 10 * time.Millisecond
		w, _ := New(wCfg, reg)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = w.Run(ctx)
		}()
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sub, err := jobCli.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
			RequestId: fmt.Sprintf("bench-lg-%d-%d", numWorkers, i),
			Workload:  string(workloads.CountPrimesV1),
			ChunkSize: 250000,
			Params: &nexusv1.SubmitJobRequest_CountPrimes{
				CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 2000000},
			},
		})
		if err != nil {
			b.Fatal(err)
		}
		res := waitForJobTerminal(b, jobCli, sub.GetJobId(), 30*time.Second)
		if res.GetState() != nexusv1.JobState_JOB_STATE_COMPLETED {
			b.Fatalf("unexpected state: %s", res.GetState())
		}
	}
	b.StopTimer()
	cancel()
	wg.Wait()
}

func BenchmarkLarge2M_1Worker(b *testing.B)  { benchmarkWorkersLarge(b, 1) }
func BenchmarkLarge2M_2Workers(b *testing.B) { benchmarkWorkersLarge(b, 2) }
func BenchmarkLarge2M_4Workers(b *testing.B) { benchmarkWorkersLarge(b, 4) }

func BenchmarkLarge2M_LocalSequential(b *testing.B) {
	engine, err := controller.NewDefaultLocalEngine()
	if err != nil {
		b.Fatal(err)
	}
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 2000000, ChunkSize: 250000}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		job, _, err := engine.RunJob(context.Background(), controller.RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    spec,
		})
		if err != nil || job.State != domain.JobStateCompleted {
			b.Fatalf("RunJob failed: %v", err)
		}
	}
}
