package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/observability"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Server hosts the Phase 02 gRPC controller runtime (JobService and WorkerService).
// All controller state is authoritative in the backing DistributedStore.
type Server struct {
	nexusv1.UnimplementedJobServiceServer
	nexusv1.UnimplementedWorkerServiceServer
	nexusv1.UnimplementedManagementServiceServer

	cfg       config.ControllerConfig
	store     store.DistributedStore
	workloads *workloads.Registry
	registry  *WorkerRegistry
	scheduler *Scheduler
	metrics   *observability.Metrics
	logger    *slog.Logger

	grpcServer *grpc.Server
	jobSeq     atomic.Uint64
	storeClose func() error

	mu       sync.Mutex
	listener net.Listener
	serving  bool
	stopCh   chan struct{}
	wg       sync.WaitGroup
}

// NewServer constructs a validated gRPC controller Server.
func NewServer(cfg config.ControllerConfig, st store.DistributedStore, reg *workloads.Registry) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidEngineConfig, err)
	}
	if st == nil {
		return nil, fmt.Errorf("%w: store must not be nil", ErrInvalidEngineConfig)
	}
	if reg == nil {
		return nil, fmt.Errorf("%w: workload registry must not be nil", ErrInvalidEngineConfig)
	}

	applyConfigDefaults(&cfg)
	if rpSetter, ok := st.(interface {
		SetRetryPolicy(config.RetryPolicy) error
	}); ok {
		if err := rpSetter.SetRetryPolicy(cfg.Retry); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidEngineConfig, err)
		}
	}

	workerReg, err := NewWorkerRegistry(st, reg, cfg.SessionTimeout)
	if err != nil {
		return nil, err
	}
	sched, err := NewScheduler(st, reg, cfg.Lease, cfg.SessionTimeout, cfg.NoWorkRetryDelay)
	if err != nil {
		return nil, err
	}

	mode := cfg.EffectiveSecurityMode()
	var sem chan struct{}
	if cfg.MaxConcurrentRequests > 0 {
		sem = make(chan struct{}, cfg.MaxConcurrentRequests)
	}
	metrics := observability.NewMetrics()
	logger := slog.Default()

	serverOpts := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(cfg.MaxMessageSize),
		grpc.MaxSendMsgSize(cfg.MaxMessageSize),
		grpc.MaxConcurrentStreams(cfg.MaxConcurrentStreams),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:              30 * time.Second,
			Timeout:           10 * time.Second,
			MaxConnectionIdle: 5 * time.Minute,
		}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             5 * time.Second,
			PermitWithoutStream: true,
		}),
		grpc.UnaryInterceptor(makeAuthUnaryInterceptor(mode, sem, metrics, logger)),
		grpc.StreamInterceptor(rejectAllStreamsInterceptor),
		grpc.UnknownServiceHandler(func(_ any, _ grpc.ServerStream) error {
			return status.Error(codes.PermissionDenied, "unknown or unauthorized RPC service")
		}),
	}
	if mode == security.SecurityModeMTLS {
		tlsCfg, err := security.LoadServerTLSConfig(cfg.TLS)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidEngineConfig, err)
		}
		serverOpts = append(serverOpts, grpc.Creds(credentials.NewTLS(tlsCfg)))
	}

	grpcSrv := grpc.NewServer(serverOpts...)

	s := &Server{
		cfg:        cfg,
		store:      st,
		workloads:  reg,
		registry:   workerReg,
		scheduler:  sched,
		metrics:    metrics,
		logger:     logger,
		grpcServer: grpcSrv,
		stopCh:     make(chan struct{}),
	}

	nexusv1.RegisterJobServiceServer(grpcSrv, s)
	nexusv1.RegisterWorkerServiceServer(grpcSrv, s)
	nexusv1.RegisterManagementServiceServer(grpcSrv, s)
	return s, nil
}

// NewDefaultServer constructs a controller Server with the configured store backend and workload registry.
func NewDefaultServer(cfg config.ControllerConfig) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidEngineConfig, err)
	}
	applyConfigDefaults(&cfg)
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		return nil, err
	}
	limits := store.StoreLimits{
		MaxJobs:           cfg.MaxJobs,
		MaxTotalTasks:     cfg.MaxTotalTasks,
		MaxWorkers:        cfg.MaxWorkers,
		MaxSlotsPerWorker: cfg.MaxSlotsPerWorker,
		RetryPolicy:       cfg.Retry,
	}

	backend := cfg.StoreBackend
	if backend == "" {
		backend = config.StoreBackendMemory
	}
	var st store.DistributedStore
	var closeFn func() error
	switch backend {
	case config.StoreBackendMemory:
		st = store.NewMemoryStoreWithLimits(limits)
	case config.StoreBackendPostgres:
		pgStore, err := postgres.NewPostgresStore(context.Background(), postgres.Options{
			Database:       cfg.Database,
			Limits:         limits,
			SessionTimeout: cfg.SessionTimeout,
		})
		if err != nil {
			return nil, err
		}
		st = pgStore
		closeFn = pgStore.Close
	default:
		return nil, fmt.Errorf("%w: unsupported store backend %q", ErrInvalidEngineConfig, cfg.StoreBackend)
	}

	srv, err := NewServer(cfg, st, reg)
	if err != nil {
		if closeFn != nil {
			_ = closeFn()
		}
		return nil, err
	}
	srv.storeClose = closeFn
	return srv, nil
}

func applyConfigDefaults(cfg *config.ControllerConfig) {
	if cfg.SessionTimeout <= 0 {
		cfg.SessionTimeout = config.DefaultSessionTimeout
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = config.DefaultCallTimeout
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = config.DefaultShutdownTimeout
	}
	if cfg.MaxMessageSize <= 0 {
		cfg.MaxMessageSize = config.DefaultMaxMessageSize
	}
	if cfg.MaxJobs <= 0 {
		cfg.MaxJobs = config.DefaultMaxJobs
	}
	if cfg.MaxTotalTasks <= 0 {
		cfg.MaxTotalTasks = config.DefaultMaxTotalTasks
	}
	if cfg.MaxWorkers <= 0 {
		cfg.MaxWorkers = config.DefaultMaxWorkers
	}
	if cfg.MaxSlotsPerWorker <= 0 {
		cfg.MaxSlotsPerWorker = config.DefaultMaxSlotsPerWorker
	}
	if cfg.MaxConcurrentStreams == 0 {
		cfg.MaxConcurrentStreams = config.DefaultMaxConcurrentStreams
	}
	if cfg.MaxConcurrentRequests <= 0 {
		cfg.MaxConcurrentRequests = config.DefaultMaxConcurrentRequests
	}
	if cfg.SecurityMode == "" {
		cfg.SecurityMode = cfg.EffectiveSecurityMode()
	}
}

// Start binds the configured loopback address and starts serving gRPC requests in the background.
func (s *Server) Start() (net.Addr, error) {
	lis, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return nil, err
	}
	if err := s.StartWithListener(lis); err != nil {
		_ = lis.Close()
		return nil, err
	}
	return lis.Addr(), nil
}

// StartWithListener starts serving gRPC requests on an existing listener.
func (s *Server) StartWithListener(lis net.Listener) error {
	if lis == nil {
		return fmt.Errorf("%w: listener must not be nil", ErrInvalidEngineConfig)
	}
	if s.cfg.EffectiveSecurityMode() == security.SecurityModeLoopback {
		if tcpAddr, ok := lis.Addr().(*net.TCPAddr); ok && tcpAddr.IP != nil && !tcpAddr.IP.IsLoopback() {
			return fmt.Errorf("%w: plaintext loopback mode cannot serve on non-loopback listener %s", ErrInvalidEngineConfig, lis.Addr().String())
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.serving {
		return errors.New("controller server already running")
	}
	s.listener = lis
	s.serving = true
	s.stopCh = make(chan struct{})

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		s.runSweeper()
	}()
	go func() {
		defer s.wg.Done()
		_ = s.grpcServer.Serve(lis)
	}()
	s.logger.Info("controller started",
		"listen_addr", lis.Addr().String(),
		"store_backend", s.cfg.StoreBackend,
		"security_mode", string(s.cfg.EffectiveSecurityMode()),
	)
	return nil
}

// Metrics returns the controller's bounded observability metrics registry.
func (s *Server) Metrics() *observability.Metrics {
	return s.metrics
}

// Ready reports whether the controller is actively serving and its backing store is healthy.
func (s *Server) Ready(ctx context.Context) error {
	s.mu.Lock()
	serving := s.serving
	s.mu.Unlock()
	if !serving {
		return errors.New("controller not serving")
	}
	if rc, ok := s.store.(interface{ Ready(context.Context) error }); ok {
		return rc.Ready(ctx)
	}
	return nil
}

// Shutdown gracefully stops the gRPC server and background sweeper within the bounded timeout.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if !s.serving {
		s.mu.Unlock()
		return nil
	}
	s.serving = false
	close(s.stopCh)
	s.mu.Unlock()

	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
		defer cancel()
	}

	done := make(chan struct{})
	go func() {
		s.grpcServer.GracefulStop()
		close(done)
	}()

	var err error
	select {
	case <-done:
	case <-ctx.Done():
		s.grpcServer.Stop()
		err = ctx.Err()
	}

	s.wg.Wait()
	if s.storeClose != nil {
		if closeErr := s.storeClose(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	s.logger.Info("controller stopped")
	return err
}

func (s *Server) runSweeper() {
	interval := s.cfg.Lease.RenewalInterval
	if interval <= 0 || interval > time.Second {
		interval = time.Second
	}
	if s.cfg.SessionTimeout > 0 && s.cfg.SessionTimeout/2 < interval {
		interval = s.cfg.SessionTimeout / 2
	}
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			var expiredAttempts, expiredSessions, failedJobs int
			if outcomeStore, ok := s.store.(interface {
				ExpireLeasesAndSessionsWithOutcomes(time.Duration) (int, int, int)
			}); ok {
				expiredAttempts, expiredSessions, failedJobs = outcomeStore.ExpireLeasesAndSessionsWithOutcomes(s.cfg.SessionTimeout)
			} else {
				expiredAttempts, expiredSessions = s.store.ExpireLeasesAndSessions(s.cfg.SessionTimeout)
			}
			if expiredAttempts > 0 || expiredSessions > 0 {
				s.metrics.AddLeaseExpirations(int64(expiredAttempts))
				s.logger.Info("controller sweeper processed expirations",
					"expired_attempts", expiredAttempts,
					"expired_sessions", expiredSessions,
				)
			}
			for i := 0; i < failedJobs; i++ {
				s.metrics.IncJobOutcome(string(store.JobOutcomeFailed))
			}
			sumCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			if summary, err := s.store.GetClusterSummary(sumCtx, s.cfg.SessionTimeout); err == nil {
				s.metrics.SetWorkerCapacity(int64(summary.ActiveWorkers), int64(summary.TotalSlots), int64(summary.OccupiedSlots))
			}
			cancel()
		}
	}
}

func (s *Server) nextJobID() (domain.JobID, error) {
	if gen, ok := s.store.(interface{ NextJobID() (domain.JobID, error) }); ok {
		return gen.NextJobID()
	}
	return domain.JobID(fmt.Sprintf("job-%06d", s.jobSeq.Add(1))), nil
}

func (s *Server) mapStoreRPCError(err error) error {
	switch {
	case errors.Is(err, store.ErrUnauthorized):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, store.ErrDatabaseUnavailable):
		if s.metrics != nil {
			s.metrics.IncDBError()
		}
		if s.logger != nil {
			s.logger.Error("database unavailable", "error", err.Error())
		}
		return status.Error(codes.Unavailable, err.Error())
	case errors.Is(err, store.ErrControllerFenced):
		if s.metrics != nil {
			s.metrics.IncDBError()
		}
		if s.logger != nil {
			s.logger.Error("controller authority fenced", "error", err.Error())
		}
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

// Addr returns the bound listener address, or empty string if not started.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

// SubmitJob creates a new job atomically or returns the existing job for an identical request_id.
func (s *Server) SubmitJob(ctx context.Context, req *nexusv1.SubmitJobRequest) (*nexusv1.SubmitJobResponse, error) {
	principal, err := requireClientPrincipal(ctx, s.cfg.EffectiveSecurityMode())
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	if req.GetRequestId() == "" {
		return nil, status.Error(codes.InvalidArgument, "request_id must not be empty")
	}
	if req.GetWorkload() == "" {
		return nil, status.Error(codes.InvalidArgument, "workload must not be empty")
	}

	workloadID := domain.WorkloadID(req.GetWorkload())
	handler, err := s.workloads.Lookup(workloadID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	cpParams := req.GetCountPrimes()
	if cpParams == nil {
		return nil, status.Error(codes.InvalidArgument, "count_primes params are required")
	}

	spec := workloads.CountPrimesSpec{
		RangeStart: cpParams.GetRangeStart(),
		RangeEnd:   cpParams.GetRangeEnd(),
		ChunkSize:  req.GetChunkSize(),
	}
	if err := handler.ValidateInput(spec); err != nil {
		if errors.Is(err, workloads.ErrResourceLimitExceeded) {
			return nil, status.Error(codes.ResourceExhausted, err.Error())
		}
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	jobID, err := s.nextJobID()
	if err != nil {
		return nil, s.mapStoreRPCError(err)
	}
	partitioned, err := handler.Partition(jobID, spec)
	if err != nil {
		if errors.Is(err, workloads.ErrResourceLimitExceeded) {
			return nil, status.Error(codes.ResourceExhausted, err.Error())
		}
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	tasks := make([]*domain.Task, 0, len(partitioned))
	for _, pt := range partitioned {
		tasks = append(tasks, &domain.Task{
			ID:       pt.ID,
			JobID:    jobID,
			Ordinal:  pt.Ordinal,
			Workload: handler.ID(),
			Input:    pt.Input,
			State:    domain.TaskStatePending,
		})
	}

	job := &domain.Job{
		ID:              jobID,
		OwnerID:         domain.PrincipalID(principal.Subject),
		RequestID:       domain.RequestID(req.GetRequestId()),
		Workload:        handler.ID(),
		WorkloadVersion: handler.Version(),
		Input:           spec,
		State:           domain.JobStatePending,
	}

	fingerprint := fmt.Sprintf("%s|start=%d|end=%d|chunk=%d", handler.ID(), spec.RangeStart, spec.RangeEnd, spec.ChunkSize)
	storedJob, deduplicated, err := s.store.SubmitJob(store.SubmitJobParams{
		OwnerID:     domain.PrincipalID(principal.Subject),
		RequestID:   domain.RequestID(req.GetRequestId()),
		Fingerprint: fingerprint,
		Job:         job,
		Tasks:       tasks,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrConflictingRequest):
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		case errors.Is(err, store.ErrResourceLimitExceeded):
			return nil, status.Error(codes.ResourceExhausted, err.Error())
		default:
			return nil, s.mapStoreRPCError(err)
		}
	}

	if !deduplicated {
		s.metrics.IncJobSubmitted()
		s.logger.Info("job submitted",
			"job_id", string(storedJob.ID),
			"workload", string(storedJob.Workload),
			"task_count", len(tasks),
		)
	}

	return &nexusv1.SubmitJobResponse{
		JobId:        string(storedJob.ID),
		State:        toProtoJobState(storedJob.State),
		CreatedAt:    timestamppb.New(storedJob.CreatedAt),
		Deduplicated: deduplicated,
	}, nil
}

const (
	defaultGetJobMaxTasks = 512
	maxGetJobMaxTasks     = 1024
)

// GetJob returns authoritative job status, progress, and terminal outcome.
func (s *Server) GetJob(ctx context.Context, req *nexusv1.GetJobRequest) (*nexusv1.GetJobResponse, error) {
	principal, err := requireClientPrincipal(ctx, s.cfg.EffectiveSecurityMode())
	if err != nil {
		return nil, err
	}
	if req == nil || req.GetJobId() == "" {
		return nil, status.Error(codes.InvalidArgument, "job_id must not be empty")
	}
	if req.GetTaskOffset() < 0 || req.GetMaxTasks() < 0 {
		return nil, status.Error(codes.InvalidArgument, "task_offset and max_tasks must be non-negative")
	}

	jobID := domain.JobID(req.GetJobId())
	ownerID := domain.PrincipalID(principal.Subject)
	if req.GetSummaryOnly() {
		job, err := s.store.GetJobForOwner(jobID, ownerID)
		if err != nil {
			if errors.Is(err, store.ErrJobNotFound) {
				return nil, status.Error(codes.NotFound, err.Error())
			}
			return nil, s.mapStoreRPCError(err)
		}
		resp, err := toProtoGetJobResponse(job, nil, nil)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return resp, nil
	}

	limit := int(req.GetMaxTasks())
	if limit == 0 {
		limit = defaultGetJobMaxTasks
	}
	if limit > maxGetJobMaxTasks {
		limit = maxGetJobMaxTasks
	}

	offset := int(req.GetTaskOffset())
	job, tasks, atts, nextOffset, truncated, err := s.store.GetJobDetailsPageForOwner(jobID, ownerID, offset, limit)
	if err != nil {
		if errors.Is(err, store.ErrJobNotFound) {
			return nil, status.Error(codes.NotFound, err.Error())
		}
		return nil, s.mapStoreRPCError(err)
	}
	resp, err := toProtoGetJobResponse(job, tasks, atts)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	// Guard against exceeding gRPC MaxMessageSize (leave headroom for framing/headers).
	maxBytes := s.cfg.MaxMessageSize
	if maxBytes <= 0 {
		maxBytes = config.DefaultMaxMessageSize
	}
	budget := maxBytes - 4096
	if budget < 1024 {
		budget = maxBytes
	}
	for len(resp.Tasks) > 0 && proto.Size(resp) > budget {
		newLen := len(resp.Tasks) / 2
		resp.Tasks = resp.Tasks[:newLen]
		truncated = true
		nextOffset = offset + newLen
	}
	resp.TasksTruncated = truncated
	if truncated {
		resp.NextTaskOffset = int32(nextOffset)
	}
	return resp, nil
}

// CancelJob atomically cancels a job and revokes unfinished task ownership.
func (s *Server) CancelJob(ctx context.Context, req *nexusv1.CancelJobRequest) (*nexusv1.CancelJobResponse, error) {
	principal, err := requireClientPrincipal(ctx, s.cfg.EffectiveSecurityMode())
	if err != nil {
		return nil, err
	}
	if req == nil || req.GetJobId() == "" {
		return nil, status.Error(codes.InvalidArgument, "job_id must not be empty")
	}
	var (
		job          *domain.Job
		transitioned bool
	)
	if outcomeStore, ok := s.store.(interface {
		CancelJobForOwnerWithOutcome(domain.JobID, domain.PrincipalID, string) (*domain.Job, bool, error)
	}); ok {
		job, transitioned, err = outcomeStore.CancelJobForOwnerWithOutcome(domain.JobID(req.GetJobId()), domain.PrincipalID(principal.Subject), req.GetReason())
	} else {
		job, err = s.store.CancelJobForOwner(domain.JobID(req.GetJobId()), domain.PrincipalID(principal.Subject), req.GetReason())
		transitioned = err == nil
	}
	if err != nil {
		switch {
		case errors.Is(err, store.ErrJobNotFound):
			return nil, status.Error(codes.NotFound, err.Error())
		case errors.Is(err, domain.ErrInvalidStateTransition):
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		default:
			return nil, s.mapStoreRPCError(err)
		}
	}
	cancelledAt := job.UpdatedAt
	if job.CompletedAt != nil {
		cancelledAt = *job.CompletedAt
	}
	if transitioned {
		s.metrics.IncJobOutcome(string(store.JobOutcomeCancelled))
		s.logger.Info("job cancelled", "job_id", string(job.ID))
	}
	return &nexusv1.CancelJobResponse{
		JobId:       string(job.ID),
		State:       toProtoJobState(job.State),
		CancelledAt: timestamppb.New(cancelledAt),
	}, nil
}

// RegisterWorker registers a worker instance and establishes an authoritative session.
func (s *Server) RegisterWorker(ctx context.Context, req *nexusv1.RegisterWorkerRequest) (*nexusv1.RegisterWorkerResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	principal, err := authorizeWorkerRequest(ctx, s.cfg.EffectiveSecurityMode(), req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	supported := make([]domain.WorkloadID, len(req.GetSupportedWorkloads()))
	for i, w := range req.GetSupportedWorkloads() {
		supported[i] = domain.WorkloadID(w)
	}

	sess, deduplicated, err := s.registry.RegisterForPrincipal(
		domain.PrincipalID(principal.Subject),
		domain.WorkerID(req.GetWorkerId()),
		domain.RegistrationID(req.GetRegistrationId()),
		supported,
		req.GetAvailableSlots(),
	)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidWorkerRegistration), errors.Is(err, store.ErrInvalidStoreInput):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, store.ErrConflictingRegistration), errors.Is(err, store.ErrSessionInactive), errors.Is(err, store.ErrSessionActive):
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		case errors.Is(err, store.ErrResourceLimitExceeded):
			return nil, status.Error(codes.ResourceExhausted, err.Error())
		default:
			return nil, s.mapStoreRPCError(err)
		}
	}

	if !deduplicated {
		s.logger.Info("worker registered",
			"worker_id", string(sess.WorkerID),
			"session_id", string(sess.SessionID),
			"slots", req.GetAvailableSlots(),
		)
	}

	return &nexusv1.RegisterWorkerResponse{
		WorkerId:          string(sess.WorkerID),
		SessionId:         string(sess.SessionID),
		HeartbeatInterval: durationpb.New(s.cfg.HeartbeatInterval),
		LeaseDuration:     durationpb.New(s.cfg.Lease.LeaseDuration),
		RegisteredAt:      timestamppb.New(sess.RegisteredAt),
		Deduplicated:      deduplicated,
	}, nil
}

// Heartbeat updates worker liveness without renewing task leases.
func (s *Server) Heartbeat(ctx context.Context, req *nexusv1.HeartbeatRequest) (*nexusv1.HeartbeatResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	principal, err := authorizeWorkerRequest(ctx, s.cfg.EffectiveSecurityMode(), req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	serverTime, err := s.registry.HeartbeatForPrincipal(domain.PrincipalID(principal.Subject), domain.WorkerID(req.GetWorkerId()), domain.SessionID(req.GetSessionId()), req.GetAvailableSlots())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrUnauthorized):
			return nil, status.Error(codes.PermissionDenied, err.Error())
		case errors.Is(err, ErrInvalidWorkerRegistration), errors.Is(err, store.ErrInvalidStoreInput):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, store.ErrWorkerNotFound):
			return nil, status.Error(codes.NotFound, err.Error())
		case errors.Is(err, store.ErrSessionInactive):
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		default:
			return nil, s.mapStoreRPCError(err)
		}
	}

	return &nexusv1.HeartbeatResponse{
		Acknowledged: true,
		SessionValid: true,
		ServerTime:   timestamppb.New(serverTime),
	}, nil
}

// ClaimTask pulls at most one compatible pending task for a worker execution slot.
func (s *Server) ClaimTask(ctx context.Context, req *nexusv1.ClaimTaskRequest) (*nexusv1.ClaimTaskResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	principal, err := authorizeWorkerRequest(ctx, s.cfg.EffectiveSecurityMode(), req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	supported := make([]domain.WorkloadID, len(req.GetSupportedWorkloads()))
	for i, w := range req.GetSupportedWorkloads() {
		supported[i] = domain.WorkloadID(w)
	}

	outcome, err := s.scheduler.Claim(ClaimRequest{
		PrincipalID:        domain.PrincipalID(principal.Subject),
		WorkerID:           domain.WorkerID(req.GetWorkerId()),
		SessionID:          domain.SessionID(req.GetSessionId()),
		SlotID:             domain.SlotID(req.GetSlotId()),
		ClaimID:            domain.ClaimID(req.GetClaimId()),
		SupportedWorkloads: supported,
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidClaimRequest), errors.Is(err, store.ErrInvalidStoreInput):
			return nil, status.Error(codes.InvalidArgument, err.Error())
		case errors.Is(err, store.ErrWorkerNotFound):
			return nil, status.Error(codes.NotFound, err.Error())
		case errors.Is(err, store.ErrSessionInactive),
			errors.Is(err, store.ErrSlotOccupied),
			errors.Is(err, store.ErrNoAvailableSlots),
			errors.Is(err, store.ErrConflictingClaim),
			errors.Is(err, store.ErrClaimRevokedOrExpired):
			return nil, status.Error(codes.FailedPrecondition, err.Error())
		case errors.Is(err, store.ErrResourceLimitExceeded):
			return nil, status.Error(codes.ResourceExhausted, err.Error())
		default:
			return nil, s.mapStoreRPCError(err)
		}
	}

	if outcome.NoWork {
		return &nexusv1.ClaimTaskResponse{
			Outcome: &nexusv1.ClaimTaskResponse_NoWork{
				NoWork: &nexusv1.NoWork{
					RetryDelay: durationpb.New(s.scheduler.NoWorkRetryDelay()),
					Reason:     "no compatible pending tasks",
				},
			},
		}, nil
	}

	assignment, err := toProtoTaskAssignment(outcome.Task, outcome.Attempt, s.cfg.Lease.LeaseDuration, s.cfg.Lease.AttemptDeadline)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	s.metrics.IncTaskClaim()
	s.logger.Debug("task claimed",
		"job_id", string(outcome.Task.JobID),
		"task_id", string(outcome.Task.ID),
		"attempt_id", string(outcome.Attempt.ID),
		"worker_id", req.GetWorkerId(),
		"session_id", req.GetSessionId(),
		"workload", string(outcome.Task.Workload),
	)
	return &nexusv1.ClaimTaskResponse{
		Outcome: &nexusv1.ClaimTaskResponse_Assignment{
			Assignment: assignment,
		},
	}, nil
}

// RenewLease explicitly extends an active attempt's lease up to its hard execution deadline.
func (s *Server) RenewLease(ctx context.Context, req *nexusv1.RenewLeaseRequest) (*nexusv1.RenewLeaseResponse, error) {
	if req == nil || req.GetWorkerId() == "" || req.GetSessionId() == "" || req.GetTaskId() == "" || req.GetAttemptId() == "" {
		return nil, status.Error(codes.InvalidArgument, "worker_id, session_id, task_id, and attempt_id must not be empty")
	}
	principal, err := authorizeWorkerRequest(ctx, s.cfg.EffectiveSecurityMode(), req.GetWorkerId())
	if err != nil {
		return nil, err
	}

	att, err := s.store.RenewLeaseForPrincipal(
		domain.PrincipalID(principal.Subject),
		domain.WorkerID(req.GetWorkerId()),
		domain.SessionID(req.GetSessionId()),
		domain.TaskID(req.GetTaskId()),
		domain.AttemptID(req.GetAttemptId()),
		s.cfg.Lease.LeaseDuration,
		s.cfg.SessionTimeout,
	)
	if err != nil {
		if errors.Is(err, store.ErrUnauthorized) {
			return nil, status.Error(codes.PermissionDenied, err.Error())
		}
		return &nexusv1.RenewLeaseResponse{
			Renewed:         false,
			RejectionReason: err.Error(),
		}, nil
	}

	grantedLease := att.LeaseExpiresAt.Sub(att.UpdatedAt)
	if grantedLease <= 0 || grantedLease > s.cfg.Lease.LeaseDuration {
		grantedLease = s.cfg.Lease.LeaseDuration
	}
	return &nexusv1.RenewLeaseResponse{
		Renewed:        true,
		LeaseDuration:  durationpb.New(grantedLease),
		LeaseExpiresAt: timestamppb.New(att.LeaseExpiresAt),
	}, nil
}

// ReportResult validates ownership, records typed task outcomes, and aggregates completed jobs.
func (s *Server) ReportResult(ctx context.Context, req *nexusv1.ReportResultRequest) (*nexusv1.ReportResultResponse, error) {
	if req == nil || req.GetWorkerId() == "" || req.GetSessionId() == "" || req.GetTaskId() == "" || req.GetAttemptId() == "" {
		return nil, status.Error(codes.InvalidArgument, "worker_id, session_id, task_id, and attempt_id must not be empty")
	}
	principal, err := authorizeWorkerRequest(ctx, s.cfg.EffectiveSecurityMode(), req.GetWorkerId())
	if err != nil {
		return nil, err
	}

	var taskResult domain.TaskResult
	var taskFailure *domain.Failure

	switch out := req.GetOutcome().(type) {
	case *nexusv1.ReportResultRequest_Result:
		if out.Result == nil || out.Result.GetCountPrimes() == nil {
			return nil, status.Error(codes.InvalidArgument, "typed result payload is required")
		}
		taskResult = workloads.CountPrimesResult{
			PrimeCount: out.Result.GetCountPrimes().GetPrimeCount(),
		}
	case *nexusv1.ReportResultRequest_Failure:
		if out.Failure == nil {
			return nil, status.Error(codes.InvalidArgument, "typed failure payload is required")
		}
		taskFailure = &domain.Failure{
			Code:      fromProtoFailureCode(out.Failure.GetCode()),
			Message:   out.Failure.GetMessage(),
			Retryable: out.Failure.GetRetryable(),
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "result or failure outcome is required")
	}

	handler, err := s.workloads.Lookup(workloads.CountPrimesV1)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	var (
		dup     bool
		outcome store.JobOutcomeTransition
	)
	params := store.ReportResultParams{
		PrincipalID:    domain.PrincipalID(principal.Subject),
		WorkerID:       domain.WorkerID(req.GetWorkerId()),
		SessionID:      domain.SessionID(req.GetSessionId()),
		TaskID:         domain.TaskID(req.GetTaskId()),
		AttemptID:      domain.AttemptID(req.GetAttemptId()),
		Result:         taskResult,
		Failure:        taskFailure,
		ValidateResult: handler.ValidateResult,
		Aggregate:      handler.Aggregate,
	}
	if outcomeStore, ok := s.store.(interface {
		ReportResultWithOutcome(store.ReportResultParams) (bool, store.JobOutcomeTransition, error)
	}); ok {
		dup, outcome, err = outcomeStore.ReportResultWithOutcome(params)
	} else {
		dup, err = s.store.ReportResult(params)
	}
	if err != nil {
		if outcome != store.JobOutcomeNone {
			s.metrics.IncJobOutcome(string(outcome))
		}
		if errors.Is(err, store.ErrUnauthorized) {
			return nil, status.Error(codes.PermissionDenied, err.Error())
		}
		return &nexusv1.ReportResultResponse{
			Accepted:        false,
			RejectionReason: err.Error(),
		}, nil
	}

	if !dup {
		succeeded := taskFailure == nil
		s.metrics.IncTaskCompletion(succeeded)
		if !succeeded {
			s.logger.Warn("task attempt failed",
				"task_id", req.GetTaskId(),
				"attempt_id", req.GetAttemptId(),
				"worker_id", req.GetWorkerId(),
				"session_id", req.GetSessionId(),
				"failure_reason", taskFailure.Code.String(),
				"retryable", taskFailure.Retryable,
			)
		}
	}
	if outcome != store.JobOutcomeNone {
		s.metrics.IncJobOutcome(string(outcome))
	}

	return &nexusv1.ReportResultResponse{
		Accepted:  true,
		Duplicate: dup,
	}, nil
}
