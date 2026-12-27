package controller

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/observability"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// rpcRolePolicy defines the strict RBAC authorization matrix for all controller RPCs.
// Any RPC method absent from this map is denied by default (fail closed).
var rpcRolePolicy = map[string][]security.Role{
	"/nexus.v1.JobService/SubmitJob":                  {security.RoleClient},
	"/nexus.v1.JobService/GetJob":                     {security.RoleClient},
	"/nexus.v1.JobService/CancelJob":                  {security.RoleClient},
	"/nexus.v1.JobService/ListJobs":                   {security.RoleClient},
	"/nexus.v1.JobService/ListClientActivity":         {security.RoleClient},
	"/nexus.v1.WorkerService/RegisterWorker":          {security.RoleWorker},
	"/nexus.v1.WorkerService/Heartbeat":               {security.RoleWorker},
	"/nexus.v1.WorkerService/ClaimTask":               {security.RoleWorker},
	"/nexus.v1.WorkerService/RenewLease":              {security.RoleWorker},
	"/nexus.v1.WorkerService/ReportResult":            {security.RoleWorker},
	"/nexus.v1.ManagementService/GetControllerInfo":   {security.RoleClient, security.RoleObserver},
	"/nexus.v1.ManagementService/GetClusterSummary":   {security.RoleObserver},
	"/nexus.v1.ManagementService/ListWorkers":         {security.RoleObserver},
	"/nexus.v1.ManagementService/GetWorker":           {security.RoleObserver},
	"/nexus.v1.ManagementService/ListClusterActivity": {security.RoleObserver},
}

func roleAllowed(role security.Role, allowed []security.Role) bool {
	for _, r := range allowed {
		if r == role {
			return true
		}
	}
	return false
}

func makeAuthUnaryInterceptor(mode security.SecurityMode, sem chan struct{}, metrics *observability.Metrics, logger *slog.Logger) grpc.UnaryServerInterceptor {
	if logger == nil {
		logger = slog.Default()
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()
		defer func() {
			if metrics != nil {
				code := codes.OK
				if err != nil {
					code = status.Code(err)
				}
				metrics.ObserveRPC(info.FullMethod, code.String(), time.Since(start))
			}
		}()

		if sem != nil {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			default:
				return nil, status.Error(codes.ResourceExhausted, "controller concurrent request limit reached")
			}
		}

		allowedRoles, known := rpcRolePolicy[info.FullMethod]
		if !known {
			logger.Warn("rejected unknown RPC method", "rpc_method", info.FullMethod)
			return nil, status.Errorf(codes.PermissionDenied, "unknown or unauthorized RPC method %q", info.FullMethod)
		}

		switch mode {
		case security.SecurityModeMTLS:
			principal, authErr := security.ExtractPrincipalFromPeer(ctx)
			if authErr != nil {
				logger.Warn("mTLS authentication failed", "rpc_method", info.FullMethod, "error", authErr.Error())
				return nil, status.Error(codes.Unauthenticated, authErr.Error())
			}
			if !roleAllowed(principal.Role, allowedRoles) {
				logger.Warn("mTLS authorization denied", "rpc_method", info.FullMethod, "principal", principal.Subject, "role", string(principal.Role))
				return nil, status.Errorf(codes.PermissionDenied, "principal role %q is not authorized for %s", principal.Role, info.FullMethod)
			}
			ctx = security.WithPrincipal(ctx, principal)
			return handler(ctx, req)

		case security.SecurityModeLoopback:
			if p, ok := peer.FromContext(ctx); ok && p != nil && p.Addr != nil {
				if tcpAddr, ok := p.Addr.(*net.TCPAddr); ok && tcpAddr.IP != nil && !tcpAddr.IP.IsLoopback() {
					logger.Warn("loopback RPC rejected from non-loopback peer", "rpc_method", info.FullMethod)
					return nil, status.Error(codes.PermissionDenied, "plaintext RPC rejected from non-loopback peer")
				}
			}
			var principal security.Principal
			switch {
			case roleAllowed(security.RoleClient, allowedRoles):
				principal = security.Principal{
					Role:       security.RoleClient,
					ID:         "loopback",
					Subject:    security.LoopbackClientSubject,
					AuthMethod: security.AuthMethodLoopback,
				}
			case roleAllowed(security.RoleObserver, allowedRoles):
				principal = security.Principal{
					Role:       security.RoleObserver,
					ID:         "loopback",
					Subject:    security.LoopbackObserverSubject,
					AuthMethod: security.AuthMethodLoopback,
				}
			default:
				principal = security.Principal{
					Role:       security.RoleWorker,
					ID:         "loopback",
					Subject:    security.LoopbackWorkerSubject,
					AuthMethod: security.AuthMethodLoopback,
				}
			}
			ctx = security.WithPrincipal(ctx, principal)
			return handler(ctx, req)

		default:
			return nil, status.Error(codes.PermissionDenied, fmt.Sprintf("unsupported security mode %q", mode))
		}
	}
}

func rejectAllStreamsInterceptor(_ any, _ grpc.ServerStream, info *grpc.StreamServerInfo, _ grpc.StreamHandler) error {
	return status.Errorf(codes.PermissionDenied, "streaming RPC %q is not authorized", info.FullMethod)
}

func authorizeWorkerRequest(ctx context.Context, mode security.SecurityMode, reqWorkerID string) (security.Principal, error) {
	principal, ok := security.PrincipalFromContext(ctx)
	if !ok {
		if mode == security.SecurityModeLoopback {
			return security.Principal{
				Role:       security.RoleWorker,
				ID:         "loopback",
				Subject:    security.LoopbackWorkerSubject,
				AuthMethod: security.AuthMethodLoopback,
			}, nil
		}
		return security.Principal{}, status.Error(codes.Unauthenticated, "missing authenticated principal")
	}
	if principal.Role != security.RoleWorker {
		return security.Principal{}, status.Errorf(codes.PermissionDenied, "principal role %q cannot invoke worker RPC", principal.Role)
	}
	if principal.AuthMethod == security.AuthMethodMTLS && reqWorkerID != principal.ID {
		return security.Principal{}, status.Errorf(codes.PermissionDenied, "worker_id %q does not match authenticated certificate identity %q", reqWorkerID, principal.ID)
	}
	return principal, nil
}

func requireClientPrincipal(ctx context.Context, mode security.SecurityMode) (security.Principal, error) {
	principal, ok := security.PrincipalFromContext(ctx)
	if !ok {
		if mode == security.SecurityModeLoopback {
			return security.Principal{
				Role:       security.RoleClient,
				ID:         "loopback",
				Subject:    security.LoopbackClientSubject,
				AuthMethod: security.AuthMethodLoopback,
			}, nil
		}
		return security.Principal{}, status.Error(codes.Unauthenticated, "missing authenticated principal")
	}
	if principal.Role != security.RoleClient {
		return security.Principal{}, status.Errorf(codes.PermissionDenied, "principal role %q cannot invoke client RPC", principal.Role)
	}
	return principal, nil
}
