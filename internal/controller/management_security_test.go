package controller

import (
	"context"
	"net"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

func TestManagementAPIAndObserverAuthorization(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, err := security.InitCA(dir, 30, true)
	if err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	ctrlCert, ctrlKey, err := security.IssueControllerCert(caCert, caKey, dir, "controller", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, true)
	if err != nil {
		t.Fatalf("IssueControllerCert: %v", err)
	}
	aliceCert, aliceKey, err := security.IssueClientCert(caCert, caKey, dir, "alice", 30, true)
	if err != nil {
		t.Fatalf("IssueClientCert alice: %v", err)
	}
	bobCert, bobKey, err := security.IssueClientCert(caCert, caKey, dir, "bob", 30, true)
	if err != nil {
		t.Fatalf("IssueClientCert bob: %v", err)
	}
	obsCert, obsKey, err := security.IssueObserverCert(caCert, caKey, dir, "ops-ro", 30, true)
	if err != nil {
		t.Fatalf("IssueObserverCert: %v", err)
	}
	wrkCert, wrkKey, err := security.IssueWorkerCert(caCert, caKey, dir, "worker-1", 30, true)
	if err != nil {
		t.Fatalf("IssueWorkerCert: %v", err)
	}

	cfg := config.DefaultControllerConfig()
	cfg.ListenAddr = "127.0.0.1:0"
	cfg.SecurityMode = security.SecurityModeMTLS
	cfg.TLS = security.TLSConfig{
		CAFile:   caCert,
		CertFile: ctrlCert,
		KeyFile:  ctrlKey,
	}

	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	st := store.NewMemoryStore()
	srv, err := NewServer(cfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, err := srv.Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	dial := func(role security.Role, id, certPath, keyPath string) *grpc.ClientConn {
		t.Helper()
		tlsCfg, _, err := security.LoadClientTLSConfig(security.TLSConfig{
			CAFile:     caCert,
			CertFile:   certPath,
			KeyFile:    keyPath,
			ServerName: "localhost",
		}, role, id)
		if err != nil {
			t.Fatalf("LoadClientTLSConfig: %v", err)
		}
		conn, err := grpc.NewClient(addr.String(), grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
		if err != nil {
			t.Fatalf("grpc.NewClient: %v", err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	aliceConn := dial(security.RoleClient, "alice", aliceCert, aliceKey)
	bobConn := dial(security.RoleClient, "bob", bobCert, bobKey)
	obsConn := dial(security.RoleObserver, "ops-ro", obsCert, obsKey)
	wrkConn := dial(security.RoleWorker, "worker-1", wrkCert, wrkKey)

	aliceJobs := nexusv1.NewJobServiceClient(aliceConn)
	aliceMgmt := nexusv1.NewManagementServiceClient(aliceConn)
	bobJobs := nexusv1.NewJobServiceClient(bobConn)
	obsJobs := nexusv1.NewJobServiceClient(obsConn)
	obsMgmt := nexusv1.NewManagementServiceClient(obsConn)
	wrkJobs := nexusv1.NewJobServiceClient(wrkConn)
	wrkMgmt := nexusv1.NewManagementServiceClient(wrkConn)
	wrkSvc := nexusv1.NewWorkerServiceClient(wrkConn)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Register worker-1 so observer has worker telemetry.
	if _, err := wrkSvc.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId:           "worker-1",
		RegistrationId:     "reg-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
		AvailableSlots:     4,
	}); err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Alice submits two jobs; Bob submits one job.
	subA1, err := aliceJobs.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-a1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 25000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("alice SubmitJob 1: %v", err)
	}
	subA2, err := aliceJobs.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-a2",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 50000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("alice SubmitJob 2: %v", err)
	}
	subB1, err := bobJobs.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-b1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 25000,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100000},
		},
	})
	if err != nil {
		t.Fatalf("bob SubmitJob 1: %v", err)
	}

	// Owner-scoped ListJobs: Alice sees only her 2 jobs, Bob sees only his 1 job.
	listA, err := aliceJobs.ListJobs(ctx, &nexusv1.ListJobsRequest{PageSize: 10})
	if err != nil {
		t.Fatalf("alice ListJobs: %v", err)
	}
	if listA.TotalCount != 2 || len(listA.Jobs) != 2 {
		t.Fatalf("expected 2 jobs for alice, got total=%d len=%d", listA.TotalCount, len(listA.Jobs))
	}
	for _, j := range listA.Jobs {
		if j.JobId == subB1.JobId {
			t.Fatalf("alice ListJobs leaked bob's job %s", subB1.JobId)
		}
	}

	// Pagination check.
	page1, err := aliceJobs.ListJobs(ctx, &nexusv1.ListJobsRequest{PageSize: 1, Offset: 0})
	if err != nil || len(page1.Jobs) != 1 || !page1.HasMore || page1.NextOffset != 1 {
		t.Fatalf("unexpected page1: %+v, err=%v", page1, err)
	}
	_ = subA1
	_ = subA2

	// Invalid pagination rejected.
	if _, err := aliceJobs.ListJobs(ctx, &nexusv1.ListJobsRequest{PageSize: 101}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for page_size=101, got %v", err)
	}

	// Cross-client GetJob and CancelJob denied (NotFound).
	if _, err := bobJobs.GetJob(ctx, &nexusv1.GetJobRequest{JobId: subA1.JobId}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound for cross-client GetJob, got %v", err)
	}
	if _, err := bobJobs.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: subA1.JobId}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound for cross-client CancelJob, got %v", err)
	}

	// Client cannot call observer-only ManagementService RPCs.
	if _, err := aliceMgmt.ListWorkers(ctx, &nexusv1.ListWorkersRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for client ListWorkers, got %v", err)
	}
	if _, err := aliceMgmt.GetClusterSummary(ctx, &nexusv1.GetClusterSummaryRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for client GetClusterSummary, got %v", err)
	}
	if _, err := aliceMgmt.ListClusterActivity(ctx, &nexusv1.ListClusterActivityRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for client ListClusterActivity, got %v", err)
	}
	// Client CAN call GetControllerInfo.
	infoA, err := aliceMgmt.GetControllerInfo(ctx, &nexusv1.GetControllerInfoRequest{})
	if err != nil || infoA.CallerPrincipal != "client:alice" || infoA.CallerUri != "nexusgrid://client/alice" {
		t.Fatalf("unexpected GetControllerInfo for alice: %+v, err=%v", infoA, err)
	}

	// Observer CAN call read-only cluster/worker/activity RPCs.
	sum, err := obsMgmt.GetClusterSummary(ctx, &nexusv1.GetClusterSummaryRequest{})
	if err != nil || sum.TotalWorkers != 1 || sum.TotalSlots != 4 {
		t.Fatalf("unexpected GetClusterSummary: %+v, err=%v", sum, err)
	}
	wList, err := obsMgmt.ListWorkers(ctx, &nexusv1.ListWorkersRequest{})
	if err != nil || len(wList.Workers) != 1 || wList.Workers[0].PrincipalUri != "nexusgrid://worker/worker-1" {
		t.Fatalf("unexpected ListWorkers: %+v, err=%v", wList, err)
	}
	wDet, err := obsMgmt.GetWorker(ctx, &nexusv1.GetWorkerRequest{WorkerId: "worker-1"})
	if err != nil || wDet.Worker.WorkerId != "worker-1" {
		t.Fatalf("unexpected GetWorker: %+v, err=%v", wDet, err)
	}
	act, err := obsMgmt.ListClusterActivity(ctx, &nexusv1.ListClusterActivityRequest{PageSize: 20})
	if err != nil || len(act.Events) == 0 {
		t.Fatalf("unexpected ListClusterActivity: %+v, err=%v", act, err)
	}

	// Observer CANNOT submit, cancel, list client jobs, or get client job details.
	if _, err := obsJobs.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-obs",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 1000,
		Params:    &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 1000}},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for observer SubmitJob, got %v", err)
	}
	if _, err := obsJobs.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: subA1.JobId}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for observer CancelJob, got %v", err)
	}
	if _, err := obsJobs.ListJobs(ctx, &nexusv1.ListJobsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for observer ListJobs, got %v", err)
	}
	if _, err := obsJobs.GetJob(ctx, &nexusv1.GetJobRequest{JobId: subA1.JobId}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for observer GetJob, got %v", err)
	}

	// Worker CANNOT call JobService or ManagementService.
	if _, err := wrkJobs.ListJobs(ctx, &nexusv1.ListJobsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker ListJobs, got %v", err)
	}
	if _, err := wrkMgmt.GetControllerInfo(ctx, &nexusv1.GetControllerInfoRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker GetControllerInfo, got %v", err)
	}
	if _, err := wrkMgmt.ListWorkers(ctx, &nexusv1.ListWorkersRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker ListWorkers, got %v", err)
	}

	// Unknown RPC denied (fail closed).
	var emptyReq nexusv1.GetControllerInfoRequest
	var emptyResp nexusv1.GetControllerInfoResponse
	if err := aliceConn.Invoke(ctx, "/nexus.v1.UnknownService/Explode", &emptyReq, &emptyResp); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for unknown RPC, got %v", err)
	}
}
