package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ErrInvalidWorkerConfig is returned when worker configuration is invalid.
var ErrInvalidWorkerConfig = errors.New("invalid worker configuration")

// Config defines the runtime configuration for a distributed NexusGrid worker.
type Config struct {
	ControllerAddr     string
	TLS                security.TLSConfig
	WorkerID           domain.WorkerID
	Slots              int32
	SupportedWorkloads []domain.WorkloadID
	CallTimeout        time.Duration
	ReconnectBackoff   time.Duration
	MaxMessageSize     int
}

// DefaultConfig returns a valid loopback worker configuration.
func DefaultConfig(workerID domain.WorkerID, slots int32) Config {
	return Config{
		ControllerAddr:     config.DefaultListenAddr,
		WorkerID:           workerID,
		Slots:              slots,
		SupportedWorkloads: []domain.WorkloadID{workloads.CountPrimesV1},
		CallTimeout:        config.DefaultCallTimeout,
		ReconnectBackoff:   500 * time.Millisecond,
		MaxMessageSize:     config.DefaultMaxMessageSize,
	}
}

// Validate checks worker configuration boundaries.
func (c Config) Validate() error {
	if c.TLS.HasAnyPath() {
		if err := config.ValidateRemoteAddr(c.ControllerAddr); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidWorkerConfig, err)
		}
		if err := c.TLS.ValidateComplete(); err != nil {
			return fmt.Errorf("%w: invalid TLS configuration: %v", ErrInvalidWorkerConfig, err)
		}
	} else {
		if err := config.ValidateLoopbackAddr(c.ControllerAddr); err != nil {
			return fmt.Errorf("%w: %v (remote controller requires mTLS)", ErrInvalidWorkerConfig, err)
		}
	}
	if c.WorkerID == "" {
		return fmt.Errorf("%w: worker_id must not be empty", ErrInvalidWorkerConfig)
	}
	if c.Slots <= 0 || c.Slots > config.DefaultMaxSlotsPerWorker {
		return fmt.Errorf("%w: slots (%d) must be between 1 and %d", ErrInvalidWorkerConfig, c.Slots, config.DefaultMaxSlotsPerWorker)
	}
	if len(c.SupportedWorkloads) == 0 {
		return fmt.Errorf("%w: supported_workloads must not be empty", ErrInvalidWorkerConfig)
	}
	return nil
}

// Worker connects to the controller over gRPC, maintains a session, claims compatible tasks
// across concurrent execution slots, renews leases, and reports typed results.
type Worker struct {
	cfg        Config
	workloads  *workloads.Registry
	instanceID string
	claimSeq   atomic.Uint64
	regSeq     atomic.Uint64
	ready      atomic.Bool
	dialOpts   []grpc.DialOption
	now        func() time.Time
}

// Ready reports whether the worker currently holds an active registered controller session.
func (w *Worker) Ready() bool {
	return w.ready.Load()
}

// New constructs a Worker with the given configuration and workload registry.
func New(cfg Config, reg *workloads.Registry, extraDialOpts ...grpc.DialOption) (*Worker, error) {
	if reg == nil {
		return nil, fmt.Errorf("%w: workload registry must not be nil", ErrInvalidWorkerConfig)
	}
	if len(cfg.SupportedWorkloads) == 0 {
		cfg.SupportedWorkloads = reg.List()
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	for _, wid := range cfg.SupportedWorkloads {
		if _, err := reg.Lookup(wid); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidWorkerConfig, err)
		}
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = config.DefaultCallTimeout
	}
	if cfg.ReconnectBackoff <= 0 {
		cfg.ReconnectBackoff = 500 * time.Millisecond
	}
	if cfg.MaxMessageSize <= 0 {
		cfg.MaxMessageSize = config.DefaultMaxMessageSize
	}

	instanceID, err := newInstanceID(rand.Read)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWorkerConfig, err)
	}

	return &Worker{
		cfg:        cfg,
		workloads:  reg,
		instanceID: instanceID,
		dialOpts:   extraDialOpts,
		now:        time.Now,
	}, nil
}

func newInstanceID(randRead func([]byte) (int, error)) (string, error) {
	if randRead == nil {
		return "", errors.New("cryptographic random source is required for worker instance ID")
	}
	var randBuf [16]byte
	n, err := randRead(randBuf[:])
	if err != nil {
		return "", fmt.Errorf("generate worker instance ID: %w", err)
	}
	if n != len(randBuf) {
		return "", fmt.Errorf("generate worker instance ID: short random read (%d/%d bytes)", n, len(randBuf))
	}
	return hex.EncodeToString(randBuf[:]), nil
}

func (w *Worker) nowTime() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

// Run connects to the controller and runs heartbeat and slot loops until ctx is cancelled
// or an unrecoverable error occurs.
func (w *Worker) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	var creds credentials.TransportCredentials
	if w.cfg.TLS.HasAnyPath() {
		tlsCfg, _, err := security.LoadClientTLSConfig(w.cfg.TLS, security.RoleWorker, string(w.cfg.WorkerID))
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidWorkerConfig, err)
		}
		creds = credentials.NewTLS(tlsCfg)
	} else {
		if err := config.ValidateLoopbackAddr(w.cfg.ControllerAddr); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidWorkerConfig, err)
		}
		creds = insecure.NewCredentials()
	}

	opts := make([]grpc.DialOption, 0, len(w.dialOpts)+2)
	opts = append(opts,
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(w.cfg.MaxMessageSize),
			grpc.MaxCallSendMsgSize(w.cfg.MaxMessageSize),
		),
	)
	opts = append(opts, w.dialOpts...)

	conn, err := grpc.NewClient(w.cfg.ControllerAddr, opts...)
	if err != nil {
		return fmt.Errorf("dial controller %s: %w", w.cfg.ControllerAddr, err)
	}
	defer conn.Close()

	client := nexusv1.NewWorkerServiceClient(conn)

	for {
		if ctx.Err() != nil {
			return nil
		}

		regResp, err := w.registerWithRetry(ctx, client)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}

		sessionCtx, cancelSession := context.WithCancel(ctx)
		w.ready.Store(true)
		slog.Default().Info("worker session established",
			"worker_id", string(w.cfg.WorkerID),
			"session_id", regResp.GetSessionId(),
			"slots", w.cfg.Slots,
		)
		sessionErr := w.runSession(sessionCtx, client, regResp)
		w.ready.Store(false)
		cancelSession()

		if ctx.Err() != nil {
			return nil
		}
		if sessionErr != nil {
			slog.Default().Warn("worker session ended; reconnecting",
				"worker_id", string(w.cfg.WorkerID),
				"session_id", regResp.GetSessionId(),
				"error", sessionErr.Error(),
			)
			if !sleepWithContext(ctx, w.cfg.ReconnectBackoff) {
				return nil
			}
			continue
		}
		return nil
	}
}

func (w *Worker) registerWithRetry(ctx context.Context, client nexusv1.WorkerServiceClient) (*nexusv1.RegisterWorkerResponse, error) {
	supported := make([]string, len(w.cfg.SupportedWorkloads))
	for i, wid := range w.cfg.SupportedWorkloads {
		supported[i] = string(wid)
	}
	registrationID := fmt.Sprintf("%s-reg-%s-%d", w.cfg.WorkerID, w.instanceID, w.regSeq.Add(1))

	for {
		callCtx, cancel := context.WithTimeout(ctx, w.cfg.CallTimeout)
		resp, err := client.RegisterWorker(callCtx, &nexusv1.RegisterWorkerRequest{
			WorkerId:           string(w.cfg.WorkerID),
			SupportedWorkloads: supported,
			AvailableSlots:     w.cfg.Slots,
			RegistrationId:     registrationID,
		})
		cancel()

		if err == nil {
			return resp, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if isTransientGRPCError(err) {
			if !sleepWithContext(ctx, w.cfg.ReconnectBackoff) {
				return nil, ctx.Err()
			}
			continue
		}
		return nil, fmt.Errorf("register worker: %w", err)
	}
}

func (w *Worker) runSession(ctx context.Context, client nexusv1.WorkerServiceClient, reg *nexusv1.RegisterWorkerResponse) error {
	sessionID := domain.SessionID(reg.GetSessionId())
	hbInterval := reg.GetHeartbeatInterval().AsDuration()
	if hbInterval <= 0 {
		hbInterval = config.DefaultHeartbeatInterval
	}

	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()

	var (
		errMu      sync.Mutex
		sessionErr error
		wg         sync.WaitGroup
	)
	setSessionErr := func(err error) {
		errMu.Lock()
		if sessionErr == nil {
			sessionErr = err
		}
		errMu.Unlock()
		cancelSession()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		w.runHeartbeatLoop(sessionCtx, client, sessionID, hbInterval, setSessionErr)
	}()

	for i := int32(1); i <= w.cfg.Slots; i++ {
		slotID := domain.SlotID(fmt.Sprintf("slot-%d", i))
		wg.Add(1)
		go func(sid domain.SlotID) {
			defer wg.Done()
			w.runSlotLoop(sessionCtx, client, sessionID, sid, setSessionErr)
		}(slotID)
	}

	wg.Wait()
	return sessionErr
}

func (w *Worker) runHeartbeatLoop(
	ctx context.Context,
	client nexusv1.WorkerServiceClient,
	sessionID domain.SessionID,
	interval time.Duration,
	onFatal func(error),
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			callCtx, cancel := context.WithTimeout(ctx, w.cfg.CallTimeout)
			resp, err := client.Heartbeat(callCtx, &nexusv1.HeartbeatRequest{
				WorkerId:       string(w.cfg.WorkerID),
				SessionId:      string(sessionID),
				AvailableSlots: w.cfg.Slots,
			})
			cancel()

			if err != nil {
				if ctx.Err() != nil {
					return
				}
				if isSessionInvalidError(err) {
					onFatal(err)
					return
				}
				continue
			}
			if !resp.GetSessionValid() {
				onFatal(errors.New("controller reported invalid session"))
				return
			}
		}
	}
}

func (w *Worker) runSlotLoop(
	ctx context.Context,
	client nexusv1.WorkerServiceClient,
	sessionID domain.SessionID,
	slotID domain.SlotID,
	onSessionFatal func(error),
) {
	supported := make([]string, len(w.cfg.SupportedWorkloads))
	for i, wid := range w.cfg.SupportedWorkloads {
		supported[i] = string(wid)
	}

	for {
		if ctx.Err() != nil {
			return
		}

		claimID := fmt.Sprintf("%s-%s-claim-%d", w.cfg.WorkerID, slotID, w.claimSeq.Add(1))
		resp, claimSentAt, err := w.claimWithTransportRetry(ctx, client, &nexusv1.ClaimTaskRequest{
			WorkerId:           string(w.cfg.WorkerID),
			SessionId:          string(sessionID),
			SlotId:             string(slotID),
			ClaimId:            claimID,
			SupportedWorkloads: supported,
		})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if isSessionInvalidError(err) {
				onSessionFatal(err)
				return
			}
			if !sleepWithContext(ctx, w.cfg.ReconnectBackoff) {
				return
			}
			continue
		}

		switch out := resp.GetOutcome().(type) {
		case *nexusv1.ClaimTaskResponse_NoWork:
			delay := config.DefaultNoWorkRetryDelay
			if out.NoWork != nil && out.NoWork.GetRetryDelay() != nil {
				if d := out.NoWork.GetRetryDelay().AsDuration(); d > 0 {
					delay = d
				}
			}
			if !sleepWithContext(ctx, delay) {
				return
			}
		case *nexusv1.ClaimTaskResponse_Assignment:
			if out.Assignment == nil {
				continue
			}
			w.executeAssignment(ctx, client, sessionID, claimSentAt, out.Assignment)
		default:
			if !sleepWithContext(ctx, config.DefaultNoWorkRetryDelay) {
				return
			}
		}
	}
}

func (w *Worker) claimWithTransportRetry(
	ctx context.Context,
	client nexusv1.WorkerServiceClient,
	req *nexusv1.ClaimTaskRequest,
) (*nexusv1.ClaimTaskResponse, time.Time, error) {
	const maxTransportRetries = 2
	// Anchor to the earliest transmission time so retried/deduplicated claims never extend local ownership.
	firstSentAt := w.nowTime()
	for attempt := 0; ; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, w.cfg.CallTimeout)
		resp, err := client.ClaimTask(callCtx, req)
		cancel()
		if err == nil {
			return resp, firstSentAt, nil
		}
		if ctx.Err() != nil || !isTransientGRPCError(err) || attempt >= maxTransportRetries {
			return nil, time.Time{}, err
		}
		if !sleepWithContext(ctx, w.cfg.ReconnectBackoff) {
			return nil, time.Time{}, ctx.Err()
		}
	}
}

func (w *Worker) executeAssignment(
	ctx context.Context,
	client nexusv1.WorkerServiceClient,
	sessionID domain.SessionID,
	claimSentAt time.Time,
	assignment *nexusv1.TaskAssignment,
) {
	attemptDeadline := config.DefaultAttemptDeadline
	if assignment.GetAttemptDeadline() != nil {
		if d := assignment.GetAttemptDeadline().AsDuration(); d > 0 {
			attemptDeadline = d
		}
	}
	leaseDuration := config.DefaultLeaseDuration
	if assignment.GetLeaseDuration() != nil {
		if d := assignment.GetLeaseDuration().AsDuration(); d > 0 {
			leaseDuration = d
		}
	}
	renewalInterval := leaseDuration / 3
	if renewalInterval <= 0 {
		renewalInterval = leaseDuration / 2
		if renewalInterval <= 0 {
			renewalInterval = time.Millisecond
		}
	}

	now := w.nowTime()
	if claimSentAt.IsZero() || claimSentAt.After(now) {
		claimSentAt = now
	}
	hardDeadline := claimSentAt.Add(attemptDeadline)
	taskCtx, cancelTask := context.WithDeadline(ctx, hardDeadline)
	defer cancelTask()

	guard := newLeaseGuard(w.nowTime, claimSentAt, hardDeadline, leaseDuration, assignment.GetLeaseExpiresAt(), cancelTask)
	defer guard.stop()

	if guard.isLost() {
		return
	}

	var renewWg sync.WaitGroup
	renewCtx, cancelRenew := context.WithCancel(taskCtx)

	renewWg.Add(1)
	go func() {
		defer renewWg.Done()
		ticker := time.NewTicker(renewalInterval)
		defer ticker.Stop()

		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				callSentAt := w.nowTime()
				callCtx, cancel := context.WithTimeout(renewCtx, w.cfg.CallTimeout)
				resp, err := client.RenewLease(callCtx, &nexusv1.RenewLeaseRequest{
					WorkerId:  string(w.cfg.WorkerID),
					SessionId: string(sessionID),
					TaskId:    assignment.GetTaskId(),
					AttemptId: assignment.GetAttemptId(),
				})
				cancel()
				if err != nil {
					if renewCtx.Err() != nil {
						return
					}
					if !isTransientGRPCError(err) || guard.isExpired() {
						guard.markLost()
						return
					}
					continue
				}
				if !resp.GetRenewed() {
					guard.markLost()
					return
				}
				renewLeaseDur := leaseDuration
				if d := resp.GetLeaseDuration().AsDuration(); d > 0 && d < renewLeaseDur {
					renewLeaseDur = d
				}
				if !guard.applyRenewal(callSentAt, resp.GetLeaseExpiresAt(), renewLeaseDur) {
					return
				}
			}
		}
	}()

	res, execErr := w.runWorkload(taskCtx, assignment)

	cancelRenew()
	renewWg.Wait()
	guard.stop()

	if ctx.Err() != nil || guard.isLost() {
		return
	}

	reportReq := &nexusv1.ReportResultRequest{
		WorkerId:  string(w.cfg.WorkerID),
		SessionId: string(sessionID),
		TaskId:    assignment.GetTaskId(),
		AttemptId: assignment.GetAttemptId(),
	}

	if execErr != nil {
		code := nexusv1.FailureCode_FAILURE_CODE_EXECUTION_ERROR
		retryable := false
		switch {
		case errors.Is(execErr, workloads.ErrInvalidWorkloadParams),
			errors.Is(execErr, workloads.ErrUnsupportedWorkload),
			errors.Is(execErr, workloads.ErrResourceLimitExceeded):
			code = nexusv1.FailureCode_FAILURE_CODE_INVALID_INPUT
		case errors.Is(execErr, context.DeadlineExceeded):
			code = nexusv1.FailureCode_FAILURE_CODE_DEADLINE_EXCEEDED
			retryable = true
		case errors.Is(execErr, context.Canceled):
			code = nexusv1.FailureCode_FAILURE_CODE_CANCELLED
		default:
			var tempErr interface{ Temporary() bool }
			if errors.As(execErr, &tempErr) && tempErr.Temporary() {
				retryable = true
			}
		}
		reportReq.Outcome = &nexusv1.ReportResultRequest_Failure{
			Failure: &nexusv1.TaskFailure{
				Code:      code,
				Message:   execErr.Error(),
				Retryable: retryable,
			},
		}
	} else {
		cpRes, ok := res.(workloads.CountPrimesResult)
		if !ok {
			reportReq.Outcome = &nexusv1.ReportResultRequest_Failure{
				Failure: &nexusv1.TaskFailure{
					Code:    nexusv1.FailureCode_FAILURE_CODE_INTERNAL,
					Message: fmt.Sprintf("unexpected task result type %T", res),
				},
			}
		} else {
			reportReq.Outcome = &nexusv1.ReportResultRequest_Result{
				Result: &nexusv1.TaskResult{
					Output: &nexusv1.TaskResult_CountPrimes{
						CountPrimes: &nexusv1.CountPrimesResult{
							PrimeCount: cpRes.PrimeCount,
						},
					},
				},
			}
		}
	}

	w.reportWithTransportRetry(ctx, client, reportReq)
}

func (w *Worker) runWorkload(ctx context.Context, assignment *nexusv1.TaskAssignment) (domain.TaskResult, error) {
	handler, err := w.workloads.Lookup(domain.WorkloadID(assignment.GetWorkload()))
	if err != nil {
		return nil, err
	}
	cpParams := assignment.GetCountPrimes()
	if cpParams == nil {
		return nil, fmt.Errorf("%w: missing count_primes task params", workloads.ErrInvalidWorkloadParams)
	}
	return handler.Execute(ctx, workloads.CountPrimesTaskInput{
		RangeStart: cpParams.GetRangeStart(),
		RangeEnd:   cpParams.GetRangeEnd(),
	})
}

func (w *Worker) reportWithTransportRetry(
	ctx context.Context,
	client nexusv1.WorkerServiceClient,
	req *nexusv1.ReportResultRequest,
) {
	const maxRetries = 3
	for attempt := 0; attempt < maxRetries; attempt++ {
		if ctx.Err() != nil {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, w.cfg.CallTimeout)
		resp, err := client.ReportResult(callCtx, req)
		cancel()
		if err == nil {
			// Whether accepted, deduplicated, or rejected as stale ownership, do not retry locally.
			_ = resp
			return
		}
		if !isTransientGRPCError(err) {
			return
		}
		if !sleepWithContext(ctx, w.cfg.ReconnectBackoff) {
			return
		}
	}
}

func isTransientGRPCError(err error) bool {
	st, ok := status.FromError(err)
	if !ok {
		return false
	}
	return st.Code() == codes.Unavailable || st.Code() == codes.DeadlineExceeded
}

func isSessionInvalidError(err error) bool {
	st, ok := status.FromError(err)
	if !ok {
		return false
	}
	if st.Code() == codes.NotFound || st.Code() == codes.Unauthenticated {
		return true
	}
	if st.Code() == codes.FailedPrecondition {
		msg := strings.ToLower(st.Message())
		return strings.Contains(msg, "session")
	}
	return false
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// leaseGuard coordinates local lease expiration timers and renewal updates separately from the
// authoritative attempt deadline, using a monotonic generation token so stale timer callbacks or
// delayed renewal responses cannot cancel a valid renewed lease or extend execution beyond
// authoritative ownership.
type leaseGuard struct {
	mu           sync.Mutex
	nowFn        func() time.Time
	hardDeadline time.Time
	expiresAt    time.Time
	gen          uint64
	lost         bool
	stopped      bool
	timer        *time.Timer
	onExpire     func()
}

func newLeaseGuard(
	nowFn func() time.Time,
	claimSentAt time.Time,
	hardDeadline time.Time,
	leaseDuration time.Duration,
	serverExpiresAt *timestamppb.Timestamp,
	onExpire func(),
) *leaseGuard {
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	if serverExpiresAt == nil || !serverExpiresAt.IsValid() {
		// Fail closed: never invent a fallback lease when authoritative server expiry is missing or invalid.
		g := &leaseGuard{
			nowFn:        nowFn,
			hardDeadline: hardDeadline,
			lost:         true,
			onExpire:     onExpire,
		}
		if onExpire != nil {
			onExpire()
		}
		return g
	}

	if claimSentAt.IsZero() || claimSentAt.After(now) {
		claimSentAt = now
	}
	expiresAt := claimSentAt.Add(leaseDuration)
	srvExp := serverExpiresAt.AsTime()
	if srvExp.Before(expiresAt) {
		expiresAt = srvExp
	}
	if expiresAt.After(hardDeadline) {
		expiresAt = hardDeadline
	}
	if !expiresAt.After(now) {
		g := &leaseGuard{
			nowFn:        nowFn,
			hardDeadline: hardDeadline,
			expiresAt:    expiresAt,
			lost:         true,
			onExpire:     onExpire,
		}
		if onExpire != nil {
			onExpire()
		}
		return g
	}

	g := &leaseGuard{
		nowFn:        nowFn,
		hardDeadline: hardDeadline,
		expiresAt:    expiresAt,
		gen:          1,
		onExpire:     onExpire,
	}
	gen := g.gen
	g.timer = time.AfterFunc(expiresAt.Sub(now), func() {
		g.fire(gen)
	})
	return g
}

func (g *leaseGuard) fire(gen uint64) {
	g.mu.Lock()
	if g.stopped || g.lost || g.gen != gen {
		g.mu.Unlock()
		return
	}
	if g.nowFn().Before(g.hardDeadline) && g.expiresAt.Before(g.hardDeadline) {
		g.lost = true
	}
	onExpire := g.onExpire
	g.mu.Unlock()
	if onExpire != nil {
		onExpire()
	}
}

func (g *leaseGuard) expireAndNotifyLocked() {
	g.lost = true
	g.gen++
	if g.timer != nil {
		g.timer.Stop()
	}
	onExpire := g.onExpire
	g.mu.Unlock()
	if onExpire != nil {
		onExpire()
	}
}

func (g *leaseGuard) applyRenewal(callSentAt time.Time, serverExpiresAt *timestamppb.Timestamp, leaseDuration time.Duration) bool {
	g.mu.Lock()
	if g.stopped || g.lost {
		g.mu.Unlock()
		return false
	}
	now := g.nowFn()
	if !now.Before(g.hardDeadline) {
		// Reached hard deadline; cancel taskCtx so DeadlineExceeded can be reported.
		g.gen++
		if g.timer != nil {
			g.timer.Stop()
		}
		onExpire := g.onExpire
		g.mu.Unlock()
		if onExpire != nil {
			onExpire()
		}
		return false
	}
	if !now.Before(g.expiresAt) {
		g.expireAndNotifyLocked()
		return false
	}

	// Conservatively anchor relative lease extension to callSentAt so delayed RPC responses
	// cannot extend local execution ownership past the controller's lease window.
	if callSentAt.IsZero() || callSentAt.After(now) {
		callSentAt = now
	}
	newExpiry := callSentAt.Add(leaseDuration)
	if !newExpiry.After(now) {
		g.expireAndNotifyLocked()
		return false
	}
	if serverExpiresAt == nil || !serverExpiresAt.IsValid() {
		// Fail closed: never extend local ownership without a valid authoritative server expiry.
		g.expireAndNotifyLocked()
		return false
	}
	srvExp := serverExpiresAt.AsTime()
	if !srvExp.After(now) {
		// Authoritative lease expiry is already in the past; never extend locally.
		g.expireAndNotifyLocked()
		return false
	}
	if srvExp.Before(newExpiry) {
		newExpiry = srvExp
	}
	if newExpiry.After(g.hardDeadline) {
		newExpiry = g.hardDeadline
	}
	if !newExpiry.After(now) {
		g.expireAndNotifyLocked()
		return false
	}

	g.gen++
	gen := g.gen
	g.expiresAt = newExpiry
	if g.timer != nil {
		g.timer.Stop()
	}
	g.timer = time.AfterFunc(newExpiry.Sub(now), func() {
		g.fire(gen)
	})
	g.mu.Unlock()
	return true
}

func (g *leaseGuard) isExpired() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.nowFn()
	return g.lost || !now.Before(g.expiresAt) || !now.Before(g.hardDeadline)
}

func (g *leaseGuard) isLost() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lost
}

func (g *leaseGuard) markLost() {
	g.mu.Lock()
	if g.stopped || g.lost {
		g.mu.Unlock()
		return
	}
	g.expireAndNotifyLocked()
}

func (g *leaseGuard) stop() {
	g.mu.Lock()
	g.stopped = true
	g.gen++
	if g.timer != nil {
		g.timer.Stop()
	}
	g.mu.Unlock()
}
