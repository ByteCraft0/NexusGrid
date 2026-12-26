package controller_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type testPKI struct {
	dir       string
	caCert    string
	caKey     string
	ctrlCert  string
	ctrlKey   string
	aliceCert string
	aliceKey  string
	bobCert   string
	bobKey    string
	w1Cert    string
	w1Key     string
	w2Cert    string
	w2Key     string
}

func setupTestPKI(t *testing.T) testPKI {
	t.Helper()
	dir := t.TempDir()
	caCert, caKey, err := security.InitCA(dir, 30, false)
	if err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	ctrlCert, ctrlKey, err := security.IssueControllerCert(caCert, caKey, dir, "ctrl", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, false)
	if err != nil {
		t.Fatalf("IssueControllerCert: %v", err)
	}
	aliceCert, aliceKey, err := security.IssueClientCert(caCert, caKey, dir, "alice", 30, false)
	if err != nil {
		t.Fatalf("IssueClientCert(alice): %v", err)
	}
	bobCert, bobKey, err := security.IssueClientCert(caCert, caKey, dir, "bob", 30, false)
	if err != nil {
		t.Fatalf("IssueClientCert(bob): %v", err)
	}
	w1Cert, w1Key, err := security.IssueWorkerCert(caCert, caKey, dir, "w1", 30, false)
	if err != nil {
		t.Fatalf("IssueWorkerCert(w1): %v", err)
	}
	w2Cert, w2Key, err := security.IssueWorkerCert(caCert, caKey, dir, "w2", 30, false)
	if err != nil {
		t.Fatalf("IssueWorkerCert(w2): %v", err)
	}
	return testPKI{
		dir:       dir,
		caCert:    caCert,
		caKey:     caKey,
		ctrlCert:  ctrlCert,
		ctrlKey:   ctrlKey,
		aliceCert: aliceCert,
		aliceKey:  aliceKey,
		bobCert:   bobCert,
		bobKey:    bobKey,
		w1Cert:    w1Cert,
		w1Key:     w1Key,
		w2Cert:    w2Cert,
		w2Key:     w2Key,
	}
}

func startMTLSServer(t *testing.T, pki testPKI) (*controller.Server, string) {
	t.Helper()
	cfg := config.DefaultControllerConfig()
	cfg.ListenAddr = "127.0.0.1:0"
	cfg.SecurityMode = security.SecurityModeMTLS
	cfg.TLS = security.TLSConfig{
		CAFile:   pki.caCert,
		CertFile: pki.ctrlCert,
		KeyFile:  pki.ctrlKey,
	}
	st := store.NewMemoryStore()
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	srv, err := controller.NewServer(cfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, err := srv.Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})
	return srv, addr.String()
}

func dialMTLS(t *testing.T, addr string, tlsCfg *tls.Config) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestTransportSecurityMatrix(t *testing.T) {
	pki := setupTestPKI(t)
	_, addr := startMTLSServer(t, pki)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Valid mTLS client succeeds.
	aliceTLS, _, err := security.LoadClientTLSConfig(security.TLSConfig{
		CAFile: pki.caCert, CertFile: pki.aliceCert, KeyFile: pki.aliceKey, ServerName: "localhost",
	}, security.RoleClient, "alice")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig(alice): %v", err)
	}
	aliceConn := dialMTLS(t, addr, aliceTLS)
	aliceJob := nexusv1.NewJobServiceClient(aliceConn)
	subResp, err := aliceJob.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "mtls-ok-1",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 10,
		Params:    &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 20}},
	})
	if err != nil || subResp.GetJobId() == "" {
		t.Fatalf("valid mTLS SubmitJob failed: resp=%+v err=%v", subResp, err)
	}

	// 2. Plaintext client rejected by mTLS server.
	plainConn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient(plain): %v", err)
	}
	defer plainConn.Close()
	if _, err := nexusv1.NewJobServiceClient(plainConn).GetJob(ctx, &nexusv1.GetJobRequest{JobId: subResp.GetJobId()}); err == nil {
		t.Fatal("expected plaintext client to be rejected by mTLS server")
	}

	// 3. Missing client certificate rejected.
	caPoolRaw, _ := os.ReadFile(pki.caCert)
	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM(caPoolRaw)
	noClientCertConn := dialMTLS(t, addr, &tls.Config{RootCAs: caPool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if _, err := nexusv1.NewJobServiceClient(noClientCertConn).GetJob(ctx, &nexusv1.GetJobRequest{JobId: subResp.GetJobId()}); err == nil {
		t.Fatal("expected missing client cert to be rejected")
	}

	// 4. Untrusted CA rejected.
	rogueDir := t.TempDir()
	rogueCA, rogueKey, _ := security.InitCA(rogueDir, 30, false)
	rogueCliCert, rogueCliKey, _ := security.IssueClientCert(rogueCA, rogueKey, rogueDir, "alice", 30, false)
	roguePair, _ := tls.LoadX509KeyPair(rogueCliCert, rogueCliKey)
	rogueConn := dialMTLS(t, addr, &tls.Config{
		Certificates: []tls.Certificate{roguePair},
		RootCAs:      caPool,
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS12,
	})
	if _, err := nexusv1.NewJobServiceClient(rogueConn).GetJob(ctx, &nexusv1.GetJobRequest{JobId: subResp.GetJobId()}); err == nil {
		t.Fatal("expected untrusted CA client cert to be rejected")
	}

	// 5. Wrong server hostname rejected.
	wrongHostTLS := aliceTLS.Clone()
	wrongHostTLS.ServerName = "wrong.internal"
	wrongHostConn := dialMTLS(t, addr, wrongHostTLS)
	if _, err := nexusv1.NewJobServiceClient(wrongHostConn).GetJob(ctx, &nexusv1.GetJobRequest{JobId: subResp.GetJobId()}); err == nil {
		t.Fatal("expected wrong server hostname to be rejected")
	}

	// 6. Expired client certificate rejected.
	expCert, expKey := writeCustomClientCert(t, pki.caCert, pki.caKey, filepath.Join(pki.dir, "expired"), "nexusgrid://client/alice", time.Now().Add(-2*time.Hour), time.Now().Add(-1*time.Hour))
	expPair, _ := tls.LoadX509KeyPair(expCert, expKey)
	expConn := dialMTLS(t, addr, &tls.Config{
		Certificates: []tls.Certificate{expPair},
		RootCAs:      caPool,
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS12,
	})
	if _, err := nexusv1.NewJobServiceClient(expConn).GetJob(ctx, &nexusv1.GetJobRequest{JobId: subResp.GetJobId()}); err == nil {
		t.Fatal("expected expired client cert to be rejected")
	}

	// 7. Incorrect IP SAN rejected (dialing 127.0.0.1 when server cert only has 192.0.2.1).
	badIPDir := t.TempDir()
	badCtrlCert, badCtrlKey, err := security.IssueControllerCert(pki.caCert, pki.caKey, badIPDir, "badip", nil, []net.IP{net.ParseIP("192.0.2.1")}, 30, false)
	if err != nil {
		t.Fatalf("IssueControllerCert(badip): %v", err)
	}
	badCfg := config.DefaultControllerConfig()
	badCfg.ListenAddr = "127.0.0.1:0"
	badCfg.SecurityMode = security.SecurityModeMTLS
	badCfg.TLS = security.TLSConfig{CAFile: pki.caCert, CertFile: badCtrlCert, KeyFile: badCtrlKey}
	badSrv, err := controller.NewServer(badCfg, store.NewMemoryStore(), mustDefaultRegistry(t))
	if err != nil {
		t.Fatalf("NewServer(badip): %v", err)
	}
	badAddr, err := badSrv.Start()
	if err != nil {
		t.Fatalf("Start(badip): %v", err)
	}
	defer badSrv.Shutdown(context.Background())
	noSNITLS := aliceTLS.Clone()
	noSNITLS.ServerName = ""
	badIPConn := dialMTLS(t, badAddr.String(), noSNITLS)
	if _, err := nexusv1.NewJobServiceClient(badIPConn).SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "bad-ip", Workload: string(workloads.CountPrimesV1), ChunkSize: 10,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 10}},
	}); err == nil {
		t.Fatal("expected IP SAN mismatch to be rejected")
	}

	// 8. Incomplete TLS configuration and non-loopback plaintext fail closed.
	incCfg := config.DefaultControllerConfig()
	incCfg.SecurityMode = security.SecurityModeMTLS
	incCfg.TLS = security.TLSConfig{CAFile: pki.caCert}
	if _, err := controller.NewServer(incCfg, store.NewMemoryStore(), mustDefaultRegistry(t)); err == nil {
		t.Fatal("expected incomplete mTLS config to fail closed")
	}
	remotePlainCfg := config.DefaultControllerConfig()
	remotePlainCfg.ListenAddr = "0.0.0.0:9090"
	remotePlainCfg.SecurityMode = security.SecurityModeLoopback
	if err := remotePlainCfg.Validate(); err == nil {
		t.Fatal("expected plaintext on non-loopback listener to be rejected")
	}
}

func TestAuthorizationAndIsolationMatrix(t *testing.T) {
	pki := setupTestPKI(t)
	_, addr := startMTLSServer(t, pki)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	aliceTLS, _, _ := security.LoadClientTLSConfig(security.TLSConfig{CAFile: pki.caCert, CertFile: pki.aliceCert, KeyFile: pki.aliceKey, ServerName: "localhost"}, security.RoleClient, "alice")
	bobTLS, _, _ := security.LoadClientTLSConfig(security.TLSConfig{CAFile: pki.caCert, CertFile: pki.bobCert, KeyFile: pki.bobKey, ServerName: "localhost"}, security.RoleClient, "bob")
	w1TLS, _, _ := security.LoadClientTLSConfig(security.TLSConfig{CAFile: pki.caCert, CertFile: pki.w1Cert, KeyFile: pki.w1Key, ServerName: "localhost"}, security.RoleWorker, "w1")
	w2TLS, _, _ := security.LoadClientTLSConfig(security.TLSConfig{CAFile: pki.caCert, CertFile: pki.w2Cert, KeyFile: pki.w2Key, ServerName: "localhost"}, security.RoleWorker, "w2")

	aliceConn := dialMTLS(t, addr, aliceTLS)
	bobConn := dialMTLS(t, addr, bobTLS)
	w1Conn := dialMTLS(t, addr, w1TLS)
	w2Conn := dialMTLS(t, addr, w2TLS)

	aliceJob := nexusv1.NewJobServiceClient(aliceConn)
	bobJob := nexusv1.NewJobServiceClient(bobConn)
	w1Worker := nexusv1.NewWorkerServiceClient(w1Conn)
	w2Worker := nexusv1.NewWorkerServiceClient(w2Conn)

	// Cross-principal request_id isolation: alice and bob submit identical request_id.
	req := &nexusv1.SubmitJobRequest{
		RequestId: "shared-req-id",
		Workload:  string(workloads.CountPrimesV1),
		ChunkSize: 100,
		Params:    &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 100}},
	}
	aSub, err := aliceJob.SubmitJob(ctx, req)
	if err != nil {
		t.Fatalf("alice SubmitJob: %v", err)
	}
	bSub, err := bobJob.SubmitJob(ctx, req)
	if err != nil {
		t.Fatalf("bob SubmitJob: %v", err)
	}
	if aSub.GetJobId() == bSub.GetJobId() || bSub.GetDeduplicated() {
		t.Fatalf("cross-principal request_id collided: alice=%+v bob=%+v", aSub, bSub)
	}

	// Bob cannot inspect or cancel Alice's job (non-enumerating NotFound).
	if _, err := bobJob.GetJob(ctx, &nexusv1.GetJobRequest{JobId: aSub.GetJobId()}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound for bob GetJob(alice), got %v", err)
	}
	if _, err := bobJob.CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: aSub.GetJobId()}); status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound for bob CancelJob(alice), got %v", err)
	}

	// Client attempting worker-only RPCs -> PermissionDenied.
	if _, err := nexusv1.NewWorkerServiceClient(aliceConn).RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "alice", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "r1",
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for client RegisterWorker, got %v", err)
	}

	// Worker attempting client-only RPCs -> PermissionDenied.
	if _, err := nexusv1.NewJobServiceClient(w1Conn).SubmitJob(ctx, req); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker SubmitJob, got %v", err)
	}
	if _, err := nexusv1.NewJobServiceClient(w1Conn).GetJob(ctx, &nexusv1.GetJobRequest{JobId: aSub.GetJobId()}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker GetJob, got %v", err)
	}
	if _, err := nexusv1.NewJobServiceClient(w1Conn).CancelJob(ctx, &nexusv1.CancelJobRequest{JobId: aSub.GetJobId()}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker CancelJob, got %v", err)
	}

	// Unknown RPC method -> PermissionDenied.
	if err := aliceConn.Invoke(ctx, "/nexus.v1.UnknownService/Secret", &nexusv1.GetJobRequest{}, &nexusv1.GetJobResponse{}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for unknown RPC, got %v", err)
	}

	// Worker identity spoofing: w2 cert trying to register/act as w1 -> PermissionDenied.
	if _, err := w2Worker.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "spoof-reg",
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for worker identity spoofing, got %v", err)
	}

	// Legitimate w1 registration and claim.
	w1Reg, err := w1Worker.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "w1-reg-1",
	})
	if err != nil {
		t.Fatalf("w1 RegisterWorker: %v", err)
	}
	w2Reg, err := w2Worker.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w2", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "w2-reg-1",
	})
	if err != nil {
		t.Fatalf("w2 RegisterWorker: %v", err)
	}
	_ = w2Reg

	claimResp, err := w1Worker.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: w1Reg.GetSessionId(), SlotId: "slot-0", ClaimId: "w1-claim-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || claimResp.GetAssignment() == nil {
		t.Fatalf("w1 ClaimTask: resp=%+v err=%v", claimResp, err)
	}
	assign := claimResp.GetAssignment()

	// Session impersonation: w2 using w1's session_id -> PermissionDenied.
	if _, err := w2Worker.Heartbeat(ctx, &nexusv1.HeartbeatRequest{
		WorkerId: "w2", SessionId: w1Reg.GetSessionId(), AvailableSlots: 1,
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for Heartbeat session impersonation, got %v", err)
	}
	if _, err := w2Worker.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w2", SessionId: w1Reg.GetSessionId(), SlotId: "slot-0", ClaimId: "w2-hijack",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for ClaimTask session impersonation, got %v", err)
	}

	// Unauthorized lease renewal & result reporting -> PermissionDenied.
	if _, err := w2Worker.RenewLease(ctx, &nexusv1.RenewLeaseRequest{
		WorkerId: "w2", SessionId: w2Reg.GetSessionId(), TaskId: assign.GetTaskId(), AttemptId: assign.GetAttemptId(),
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for unauthorized RenewLease, got %v", err)
	}
	if _, err := w2Worker.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w2", SessionId: w2Reg.GetSessionId(), TaskId: assign.GetTaskId(), AttemptId: assign.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 25}}},
		},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for unauthorized ReportResult, got %v", err)
	}

	// Legitimate w1 completes task, then w2 cannot replay it -> PermissionDenied.
	repOK, err := w1Worker.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w1", SessionId: w1Reg.GetSessionId(), TaskId: assign.GetTaskId(), AttemptId: assign.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 25}}},
		},
	})
	if err != nil || !repOK.GetAccepted() {
		t.Fatalf("w1 ReportResult: resp=%+v err=%v", repOK, err)
	}
	if _, err := w2Worker.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w2", SessionId: w2Reg.GetSessionId(), TaskId: assign.GetTaskId(), AttemptId: assign.GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{
			Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 25}}},
		},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for cross-principal historical replay, got %v", err)
	}
}

func writeCustomClientCert(t *testing.T, caCertPath, caKeyPath, prefix, uriStr string, notBefore, notAfter time.Time) (string, string) {
	t.Helper()
	caRaw, _ := os.ReadFile(caCertPath)
	caBlk, _ := pem.Decode(caRaw)
	caCert, _ := x509.ParseCertificate(caBlk.Bytes)

	keyRaw, _ := os.ReadFile(caKeyPath)
	keyBlk, _ := pem.Decode(keyRaw)
	parsedKey, _ := x509.ParsePKCS8PrivateKey(keyBlk.Bytes)
	caKey := parsedKey.(*ecdsa.PrivateKey)

	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	u, _ := url.Parse(uriStr)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(99999),
		Subject:      pkix.Name{CommonName: "custom-test"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{u},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &priv.PublicKey, caKey)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	certPath := prefix + ".crt"
	keyPath := prefix + ".key"
	_ = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	kDer, _ := x509.MarshalPKCS8PrivateKey(priv)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kDer}), 0o600)
	return certPath, keyPath
}

func mustDefaultRegistry(t *testing.T) *workloads.Registry {
	t.Helper()
	reg, err := workloads.NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry: %v", err)
	}
	return reg
}

func TestCrossSecurityModeWorkerIdentityIsolationEndToEnd(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, err := security.InitCA(dir, 30, false)
	if err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	ctrlCert, ctrlKey, err := security.IssueControllerCert(caCert, caKey, dir, "controller", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, false)
	if err != nil {
		t.Fatalf("IssueControllerCert: %v", err)
	}
	w1Cert, w1Key, err := security.IssueWorkerCert(caCert, caKey, dir, "w1", 30, false)
	if err != nil {
		t.Fatalf("IssueWorkerCert: %v", err)
	}
	cliCert, cliKey, err := security.IssueClientCert(caCert, caKey, dir, "alice", 30, false)
	if err != nil {
		t.Fatalf("IssueClientCert: %v", err)
	}

	st := store.NewMemoryStore()
	reg := mustDefaultRegistry(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Phase A: Start controller in mTLS mode, submit job, register w1, claim task.
	mtlsCfg := config.DefaultControllerConfig()
	mtlsCfg.ListenAddr = "127.0.0.1:0"
	mtlsCfg.SecurityMode = security.SecurityModeMTLS
	mtlsCfg.TLS = security.TLSConfig{CAFile: caCert, CertFile: ctrlCert, KeyFile: ctrlKey}
	srv1, err := controller.NewServer(mtlsCfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer(mtls): %v", err)
	}
	addr1, err := srv1.Start()
	if err != nil {
		t.Fatalf("Start(mtls): %v", err)
	}

	cliTLS, _, err := security.LoadClientTLSConfig(security.TLSConfig{CAFile: caCert, CertFile: cliCert, KeyFile: cliKey, ServerName: "localhost"}, security.RoleClient, "alice")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig(client): %v", err)
	}
	w1TLS, _, err := security.LoadClientTLSConfig(security.TLSConfig{CAFile: caCert, CertFile: w1Cert, KeyFile: w1Key, ServerName: "localhost"}, security.RoleWorker, "w1")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig(w1): %v", err)
	}
	cliConn := dialMTLS(t, addr1.String(), cliTLS)
	w1Conn := dialMTLS(t, addr1.String(), w1TLS)

	if _, err := nexusv1.NewJobServiceClient(cliConn).SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: "req-cross-mode", Workload: string(workloads.CountPrimesV1), ChunkSize: 10,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 20}},
	}); err != nil {
		t.Fatalf("SubmitJob: %v", err)
	}

	w1Cli := nexusv1.NewWorkerServiceClient(w1Conn)
	w1Reg, err := w1Cli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "reg-shared",
	})
	if err != nil {
		t.Fatalf("w1 RegisterWorker: %v", err)
	}
	w1Claim, err := w1Cli.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: w1Reg.GetSessionId(), SlotId: "slot-0", ClaimId: "claim-mtls-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	})
	if err != nil || w1Claim.GetAssignment() == nil {
		t.Fatalf("w1 ClaimTask: %+v err=%v", w1Claim, err)
	}
	_ = cliConn.Close()
	_ = w1Conn.Close()
	_ = srv1.Shutdown(ctx)

	// Phase B: Switch controller to loopback mode on the same store.
	loopCfg := config.DefaultControllerConfig()
	loopCfg.SecurityMode = security.SecurityModeLoopback
	srv2, err := controller.NewServer(loopCfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer(loopback): %v", err)
	}
	lis2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen(loopback): %v", err)
	}
	if err := srv2.StartWithListener(lis2); err != nil {
		t.Fatalf("StartWithListener(loopback): %v", err)
	}
	addr2 := lis2.Addr()

	loopConn, err := grpc.NewClient(addr2.String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial loopback: %v", err)
	}
	loopWorker := nexusv1.NewWorkerServiceClient(loopConn)

	// Loopback worker reusing worker_id="w1" and registration_id="reg-shared" must NOT inherit mTLS session.
	loopReg, err := loopWorker.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "reg-shared",
	})
	if err != nil {
		t.Fatalf("loopback RegisterWorker: %v", err)
	}
	if loopReg.GetDeduplicated() || loopReg.GetSessionId() == w1Reg.GetSessionId() {
		t.Fatalf("loopback worker inherited mTLS session! loop=%+v mtls=%+v", loopReg, w1Reg)
	}

	// Loopback worker cannot heartbeat, claim-replay, renew, or report result on mTLS worker's session/claim/attempt.
	if _, err := loopWorker.Heartbeat(ctx, &nexusv1.HeartbeatRequest{
		WorkerId: "w1", SessionId: w1Reg.GetSessionId(), AvailableSlots: 1,
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for loopback heartbeat on mTLS session, got %v", err)
	}
	if _, err := loopWorker.ClaimTask(ctx, &nexusv1.ClaimTaskRequest{
		WorkerId: "w1", SessionId: loopReg.GetSessionId(), SlotId: "slot-0", ClaimId: "claim-mtls-1",
		SupportedWorkloads: []string{string(workloads.CountPrimesV1)},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for loopback replay of mTLS claim_id, got %v", err)
	}
	if _, err := loopWorker.RenewLease(ctx, &nexusv1.RenewLeaseRequest{
		WorkerId: "w1", SessionId: loopReg.GetSessionId(), TaskId: w1Claim.GetAssignment().GetTaskId(), AttemptId: w1Claim.GetAssignment().GetAttemptId(),
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for loopback RenewLease on mTLS attempt, got %v", err)
	}
	if _, err := loopWorker.ReportResult(ctx, &nexusv1.ReportResultRequest{
		WorkerId: "w1", SessionId: loopReg.GetSessionId(), TaskId: w1Claim.GetAssignment().GetTaskId(), AttemptId: w1Claim.GetAssignment().GetAttemptId(),
		Outcome: &nexusv1.ReportResultRequest_Result{Result: &nexusv1.TaskResult{Output: &nexusv1.TaskResult_CountPrimes{CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: 4}}}},
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for loopback ReportResult on mTLS attempt, got %v", err)
	}
	_ = loopConn.Close()
	_ = srv2.Shutdown(ctx)

	// Phase C: Switch back to mTLS with rotated cert for w1; verify identity continuity!
	rotCert, rotKey, err := security.IssueWorkerCert(caCert, caKey, dir, "w1", 60, true)
	if err != nil {
		t.Fatalf("rotate worker cert: %v", err)
	}
	srv3, err := controller.NewServer(mtlsCfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer(mtls-2): %v", err)
	}
	addr3, err := srv3.Start()
	if err != nil {
		t.Fatalf("Start(mtls-2): %v", err)
	}
	defer srv3.Shutdown(ctx)

	w1RotTLS, _, err := security.LoadClientTLSConfig(security.TLSConfig{CAFile: caCert, CertFile: rotCert, KeyFile: rotKey, ServerName: "localhost"}, security.RoleWorker, "w1")
	if err != nil {
		t.Fatalf("LoadClientTLSConfig(w1-rot): %v", err)
	}
	w1RotConn := dialMTLS(t, addr3.String(), w1RotTLS)
	defer w1RotConn.Close()
	w1RotCli := nexusv1.NewWorkerServiceClient(w1RotConn)

	rotReg, err := w1RotCli.RegisterWorker(ctx, &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", SupportedWorkloads: []string{string(workloads.CountPrimesV1)}, AvailableSlots: 1, RegistrationId: "reg-shared",
	})
	if err != nil || !rotReg.GetDeduplicated() || rotReg.GetSessionId() != w1Reg.GetSessionId() {
		t.Fatalf("expected rotated cert for w1 to preserve session continuity, got %+v err=%v", rotReg, err)
	}
	// Cannot access loopback session even with w1 cert.
	if _, err := w1RotCli.Heartbeat(ctx, &nexusv1.HeartbeatRequest{
		WorkerId: "w1", SessionId: loopReg.GetSessionId(), AvailableSlots: 1,
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied for mTLS worker accessing loopback session, got %v", err)
	}
}
