package controller

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ListJobs lists jobs owned by the authenticated client with bounded pagination and filtering.
func (s *Server) ListJobs(ctx context.Context, req *nexusv1.ListJobsRequest) (*nexusv1.ListJobsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	principal, err := requireClientPrincipal(ctx, s.cfg.EffectiveSecurityMode())
	if err != nil {
		return nil, err
	}
	if len(req.Search) > 128 {
		return nil, status.Error(codes.InvalidArgument, "search query exceeds maximum length")
	}

	stateFilter, err := fromProtoJobStateFilter(req.StateFilter)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	res, err := s.store.ListJobsForOwner(ctx, store.JobFilter{
		OwnerID: domain.PrincipalID(principal.Subject),
		Search:  req.Search,
		State:   stateFilter,
		Offset:  int(req.Offset),
		Limit:   int(req.PageSize),
	})
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}

	out := &nexusv1.ListJobsResponse{
		Jobs:       make([]*nexusv1.JobSummary, 0, len(res.Jobs)),
		TotalCount: int32(res.TotalCount),
		NextOffset: int32(res.NextOffset),
		HasMore:    res.HasMore,
		StateCounts: &nexusv1.JobStateCounts{
			Total:     res.Counts.Total,
			Pending:   res.Counts.Pending,
			Running:   res.Counts.Running,
			Completed: res.Counts.Completed,
			Failed:    res.Counts.Failed,
			Cancelled: res.Counts.Cancelled,
		},
	}
	for _, j := range res.Jobs {
		js, err := toProtoJobSummary(j)
		if err != nil {
			return nil, status.Error(codes.Internal, "failed to encode job summary")
		}
		out.Jobs = append(out.Jobs, js)
	}
	return out, nil
}

// ListClientActivity lists chronological operational activity derived from the authenticated client's jobs.
func (s *Server) ListClientActivity(ctx context.Context, req *nexusv1.ListClientActivityRequest) (*nexusv1.ListClientActivityResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	principal, err := requireClientPrincipal(ctx, s.cfg.EffectiveSecurityMode())
	if err != nil {
		return nil, err
	}
	if len(req.Search) > 128 || len(req.EventType) > 64 {
		return nil, status.Error(codes.InvalidArgument, "filter exceeds maximum length")
	}
	sev, err := fromProtoActivitySeverity(req.SeverityFilter)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	var since *time.Time
	if req.Since != nil {
		t := req.Since.AsTime().UTC()
		since = &t
	}

	res, err := s.store.ListActivity(ctx, store.ActivityFilter{
		OwnerID:     domain.PrincipalID(principal.Subject),
		ClusterWide: false,
		Search:      req.Search,
		Severity:    sev,
		EventType:   req.EventType,
		Since:       since,
		Offset:      int(req.Offset),
		Limit:       int(req.PageSize),
	})
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}
	return &nexusv1.ListClientActivityResponse{
		Events:     toProtoActivityEvents(res.Events),
		TotalCount: int32(res.TotalCount),
		NextOffset: int32(res.NextOffset),
		HasMore:    res.HasMore,
	}, nil
}

// GetControllerInfo returns non-secret controller metadata and caller identity/scope info.
func (s *Server) GetControllerInfo(ctx context.Context, _ *nexusv1.GetControllerInfoRequest) (*nexusv1.GetControllerInfoResponse, error) {
	mode := s.cfg.EffectiveSecurityMode()
	principal, ok := security.PrincipalFromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing authenticated principal")
	}
	if principal.Role != security.RoleClient && principal.Role != security.RoleObserver {
		return nil, status.Errorf(codes.PermissionDenied, "principal role %q cannot invoke GetControllerInfo", principal.Role)
	}

	sum, err := s.store.GetClusterSummary(ctx, s.cfg.SessionTimeout)
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}

	var scopes []string
	switch principal.Role {
	case security.RoleClient:
		scopes = []string{"client:submit", "client:read_own", "client:cancel_own"}
	case security.RoleObserver:
		scopes = []string{"observer:read_cluster", "observer:read_workers", "observer:read_activity"}
	}

	negotiatedTLS := ""
	var certNotBefore, certNotAfter string
	if p, ok := peer.FromContext(ctx); ok && p != nil && p.AuthInfo != nil {
		if tlsInfo, ok := p.AuthInfo.(credentials.TLSInfo); ok {
			switch tlsInfo.State.Version {
			case tls.VersionTLS13:
				negotiatedTLS = "TLS 1.3"
			case tls.VersionTLS12:
				negotiatedTLS = "TLS 1.2"
			}
			if len(tlsInfo.State.VerifiedChains) > 0 && len(tlsInfo.State.VerifiedChains[0]) > 0 {
				leaf := tlsInfo.State.VerifiedChains[0][0]
				certNotBefore = leaf.NotBefore.UTC().Format(time.RFC3339)
				certNotAfter = leaf.NotAfter.UTC().Format(time.RFC3339)
			}
		}
	}

	return &nexusv1.GetControllerInfoResponse{
		Available:            true,
		BuildVersion:         buildinfo.Version,
		ProtocolVersion:      "nexus.v1",
		StoreBackend:         sum.StoreBackend,
		SchemaVersion:        sum.SchemaVersion,
		SecurityMode:         string(mode),
		NegotiatedTlsVersion: negotiatedTLS,
		CallerPrincipal:      principal.Subject,
		CallerRole:           string(principal.Role),
		CallerUri:            principal.URI,
		AuthorizedScopes:     scopes,
		ServerTime:           timestamppb.New(time.Now().UTC()),
		AuthorityEpoch:       sum.AuthorityEpoch,
		CertNotBefore:        certNotBefore,
		CertNotAfter:         certNotAfter,
	}, nil
}

// GetClusterSummary returns authorized read-only worker and slot capacity summaries.
func (s *Server) GetClusterSummary(ctx context.Context, _ *nexusv1.GetClusterSummaryRequest) (*nexusv1.GetClusterSummaryResponse, error) {
	if _, err := requireObserverPrincipal(ctx, s.cfg.EffectiveSecurityMode()); err != nil {
		return nil, err
	}
	sum, err := s.store.GetClusterSummary(ctx, s.cfg.SessionTimeout)
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}
	return &nexusv1.GetClusterSummaryResponse{
		TotalWorkers:       sum.TotalWorkers,
		ActiveWorkers:      sum.ActiveWorkers,
		IdleWorkers:        sum.IdleWorkers,
		BusyWorkers:        sum.BusyWorkers,
		ExpiredWorkers:     sum.ExpiredWorkers,
		UnavailableWorkers: sum.UnavailableWorkers,
		TotalSlots:         sum.TotalSlots,
		OccupiedSlots:      sum.OccupiedSlots,
		AvailableSlots:     sum.AvailableSlots,
		StoreBackend:       sum.StoreBackend,
		SchemaVersion:      sum.SchemaVersion,
		AuthorityEpoch:     sum.AuthorityEpoch,
		ServerTime:         timestamppb.New(time.Now().UTC()),
	}, nil
}

// ListWorkers returns a bounded page of registered worker sessions for authorized observers.
func (s *Server) ListWorkers(ctx context.Context, req *nexusv1.ListWorkersRequest) (*nexusv1.ListWorkersResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	if _, err := requireObserverPrincipal(ctx, s.cfg.EffectiveSecurityMode()); err != nil {
		return nil, err
	}
	if len(req.Search) > 128 {
		return nil, status.Error(codes.InvalidArgument, "search query exceeds maximum length")
	}
	stFilter, err := fromProtoSessionStatus(req.StatusFilter)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	switch req.ActivityFilter {
	case "", "busy", "idle", "expired", "unavailable":
	default:
		return nil, status.Errorf(codes.InvalidArgument, "invalid activity_filter %q", req.ActivityFilter)
	}

	res, err := s.store.ListWorkers(ctx, store.WorkerFilter{
		Search:         req.Search,
		Status:         stFilter,
		ActivityState:  req.ActivityFilter,
		Offset:         int(req.Offset),
		Limit:          int(req.PageSize),
		SessionTimeout: s.cfg.SessionTimeout,
	})
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}

	out := &nexusv1.ListWorkersResponse{
		Workers:    make([]*nexusv1.WorkerSummary, 0, len(res.Workers)),
		TotalCount: int32(res.TotalCount),
		NextOffset: int32(res.NextOffset),
		HasMore:    res.HasMore,
	}
	for _, w := range res.Workers {
		out.Workers = append(out.Workers, toProtoWorkerSummary(w))
	}
	return out, nil
}

// GetWorker returns authorized session and slot details for a specific worker.
func (s *Server) GetWorker(ctx context.Context, req *nexusv1.GetWorkerRequest) (*nexusv1.GetWorkerResponse, error) {
	if req == nil || req.WorkerId == "" {
		return nil, status.Error(codes.InvalidArgument, "worker_id is required")
	}
	if _, err := requireObserverPrincipal(ctx, s.cfg.EffectiveSecurityMode()); err != nil {
		return nil, err
	}

	view, slots, err := s.store.GetWorkerDetails(ctx, domain.PrincipalID(req.PrincipalId), domain.WorkerID(req.WorkerId), s.cfg.SessionTimeout)
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}
	out := &nexusv1.GetWorkerResponse{
		Worker: toProtoWorkerSummary(*view),
		Slots:  make([]*nexusv1.WorkerSlotSummary, 0, len(slots)),
	}
	for _, sl := range slots {
		ws := &nexusv1.WorkerSlotSummary{
			SlotId:    string(sl.SlotID),
			TaskId:    string(sl.TaskID),
			JobId:     string(sl.JobID),
			AttemptId: string(sl.AttemptID),
		}
		if sl.LeaseExpiresAt != nil {
			ws.LeaseExpiresAt = timestamppb.New(*sl.LeaseExpiresAt)
		}
		out.Slots = append(out.Slots, ws)
	}
	return out, nil
}

// ListClusterActivity returns bounded chronological cluster activity without exposing private job parameters or results.
func (s *Server) ListClusterActivity(ctx context.Context, req *nexusv1.ListClusterActivityRequest) (*nexusv1.ListClusterActivityResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	if _, err := requireObserverPrincipal(ctx, s.cfg.EffectiveSecurityMode()); err != nil {
		return nil, err
	}
	if len(req.Search) > 128 || len(req.EventType) > 64 {
		return nil, status.Error(codes.InvalidArgument, "filter exceeds maximum length")
	}
	sev, err := fromProtoActivitySeverity(req.SeverityFilter)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	var since *time.Time
	if req.Since != nil {
		t := req.Since.AsTime().UTC()
		since = &t
	}

	res, err := s.store.ListActivity(ctx, store.ActivityFilter{
		ClusterWide: true,
		Search:      req.Search,
		Severity:    sev,
		EventType:   req.EventType,
		Since:       since,
		Offset:      int(req.Offset),
		Limit:       int(req.PageSize),
	})
	if err != nil {
		return nil, mapStoreErrToGRPC(err)
	}
	return &nexusv1.ListClusterActivityResponse{
		Events:     toProtoActivityEvents(res.Events),
		TotalCount: int32(res.TotalCount),
		NextOffset: int32(res.NextOffset),
		HasMore:    res.HasMore,
	}, nil
}

func requireObserverPrincipal(ctx context.Context, mode security.SecurityMode) (security.Principal, error) {
	principal, ok := security.PrincipalFromContext(ctx)
	if !ok {
		if mode == security.SecurityModeLoopback {
			return security.Principal{
				Role:       security.RoleObserver,
				ID:         "loopback",
				Subject:    security.LoopbackObserverSubject,
				AuthMethod: security.AuthMethodLoopback,
			}, nil
		}
		return security.Principal{}, status.Error(codes.Unauthenticated, "missing authenticated principal")
	}
	if principal.Role != security.RoleObserver {
		return security.Principal{}, status.Errorf(codes.PermissionDenied, "principal role %q cannot invoke observer RPC", principal.Role)
	}
	return principal, nil
}

func mapStoreErrToGRPC(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request cancelled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request deadline exceeded")
	case errors.Is(err, store.ErrInvalidStoreInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, store.ErrJobNotFound), errors.Is(err, store.ErrWorkerNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, store.ErrUnauthorized):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.Is(err, store.ErrControllerFenced), errors.Is(err, store.ErrDatabaseUnavailable):
		return status.Error(codes.Unavailable, "controller store unavailable")
	default:
		return status.Error(codes.Internal, fmt.Sprintf("internal store error"))
	}
}
