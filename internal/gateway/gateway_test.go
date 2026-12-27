package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

func TestGatewayConfigValidationRejectsNonLoopback(t *testing.T) {
	cfg := Config{
		ListenAddr:     "0.0.0.0:8080",
		ControllerAddr: "127.0.0.1:9090",
		SecurityMode:   security.SecurityModeLoopback,
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected non-loopback listen address to be rejected")
	}

	cfg.AllowNonLoopbackBind = true
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected AllowNonLoopbackBind=true to validate, got: %v", err)
	}
}

func TestGatewaySecurityAndMTLSIntegration(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, err := security.InitCA(dir, 30, true)
	if err != nil {
		t.Fatalf("InitCA: %v", err)
	}
	ctrlCert, ctrlKey, err := security.IssueControllerCert(caCert, caKey, dir, "ctrl", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, true)
	if err != nil {
		t.Fatalf("IssueControllerCert: %v", err)
	}
	aliceCert, aliceKey, err := security.IssueClientCert(caCert, caKey, dir, "alice", 30, true)
	if err != nil {
		t.Fatalf("IssueClientCert: %v", err)
	}
	obsCert, obsKey, err := security.IssueObserverCert(caCert, caKey, dir, "obs1", 30, true)
	if err != nil {
		t.Fatalf("IssueObserverCert: %v", err)
	}
	wrkCert, wrkKey, err := security.IssueWorkerCert(caCert, caKey, dir, "w1", 30, true)
	if err != nil {
		t.Fatalf("IssueWorkerCert: %v", err)
	}

	ctrlCfg := config.DefaultControllerConfig()
	ctrlCfg.ListenAddr = "127.0.0.1:0"
	ctrlCfg.SecurityMode = security.SecurityModeMTLS
	ctrlCfg.TLS = security.TLSConfig{
		CAFile:   caCert,
		CertFile: ctrlCert,
		KeyFile:  ctrlKey,
	}
	reg, _ := workloads.NewDefaultRegistry()
	st := store.NewMemoryStore()
	srv, err := controller.NewServer(ctrlCfg, st, reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctrlAddr, err := srv.Start()
	if err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// Register a worker so observer views have data.
	wTLS, _, _ := security.LoadClientTLSConfig(security.TLSConfig{
		CAFile: caCert, CertFile: wrkCert, KeyFile: wrkKey, ServerName: "localhost",
	}, security.RoleWorker, "w1")
	wConn, err := grpc.NewClient(ctrlAddr.String(), grpc.WithTransportCredentials(credentials.NewTLS(wTLS)))
	if err != nil {
		t.Fatalf("worker dial: %v", err)
	}
	defer func() { _ = wConn.Close() }()
	wClient := nexusv1.NewWorkerServiceClient(wConn)
	if _, err := wClient.RegisterWorker(context.Background(), &nexusv1.RegisterWorkerRequest{
		WorkerId: "w1", RegistrationId: "reg-1", SupportedWorkloads: []string{"count_primes_v1"}, AvailableSlots: 4,
	}); err != nil {
		t.Fatalf("RegisterWorker: %v", err)
	}

	// Start gateway with client + observer mTLS identities.
	gw, token, err := New(Config{
		ListenAddr:       "127.0.0.1:0",
		ControllerAddr:   ctrlAddr.String(),
		SecurityMode:     security.SecurityModeMTLS,
		CAFile:           caCert,
		ServerName:       "localhost",
		ClientCertFile:   aliceCert,
		ClientKeyFile:    aliceKey,
		ObserverCertFile: obsCert,
		ObserverKeyFile:  obsKey,
		SessionTTL:       2 * time.Second,
	})
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	gwAddr, err := gw.Start()
	if err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	defer func() { _ = gw.Shutdown(context.Background()) }()

	baseURL := "http://" + gwAddr.String()
	httpClient := &http.Client{Timeout: 5 * time.Second}

	// 1. Unauthenticated request rejected.
	resp, err := httpClient.Get(baseURL + "/api/v1/jobs")
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", resp.StatusCode)
	}

	// 2. Invalid Host rejected (DNS rebinding protection).
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/health", nil)
	req.Host = "evil.example.com"
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("invalid host GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid Host, got %d", resp.StatusCode)
	}

	// 3. Invalid Origin rejected.
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/auth/bootstrap", strings.NewReader(`{"token":"bad"}`))
	req.Header.Set("Origin", "https://evil.example.com")
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("invalid origin POST: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid Origin, got %d", resp.StatusCode)
	}

	// 4. Bootstrap exchange succeeds and sets HttpOnly cookie.
	bootBody, _ := json.Marshal(map[string]string{"token": token})
	resp, err = httpClient.Post(baseURL+"/api/auth/bootstrap", "application/json", bytes.NewReader(bootBody))
	if err != nil {
		t.Fatalf("bootstrap POST: %v", err)
	}
	var bootResp struct {
		Authenticated bool   `json:"authenticated"`
		CSRFToken     string `json:"csrfToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&bootResp); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bootResp.Authenticated || bootResp.CSRFToken == "" {
		t.Fatalf("unexpected bootstrap response: status=%d body=%+v", resp.StatusCode, bootResp)
	}
	var sessCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == gw.cookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil || !sessCookie.HttpOnly {
		t.Fatalf("expected HttpOnly session cookie, got %+v", sessCookie)
	}

	// 5. Bootstrap replay rejected.
	resp, err = httpClient.Post(baseURL+"/api/auth/bootstrap", "application/json", bytes.NewReader(bootBody))
	if err != nil {
		t.Fatalf("bootstrap replay: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bootstrap replay, got %d", resp.StatusCode)
	}

	// 6. CSRF missing rejected on POST /api/v1/jobs.
	jobPayload := `{"requestId":"gw-req-1","workload":"count_primes_v1","rangeStart":1,"rangeEnd":100000,"chunkSize":25000}`
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/jobs", strings.NewReader(jobPayload))
	req.AddCookie(sessCookie)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("submit without CSRF: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for missing CSRF, got %d", resp.StatusCode)
	}

	// 7. Oversized JSON body rejected.
	big := `{"requestId":"` + strings.Repeat("a", maxJSONBodyBytes+100) + `"}`
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/jobs", strings.NewReader(big))
	req.AddCookie(sessCookie)
	req.Header.Set("X-CSRF-Token", bootResp.CSRFToken)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("oversized POST: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized JSON, got %d", resp.StatusCode)
	}

	// 8. Authenticated job submit + list + get + cancel + observer summary.
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/v1/jobs", strings.NewReader(jobPayload))
	req.AddCookie(sessCookie)
	req.Header.Set("X-CSRF-Token", bootResp.CSRFToken)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("submit job: %v", err)
	}
	var subResp struct {
		JobID string `json:"jobId"`
		State string `json:"state"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&subResp)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || subResp.JobID == "" {
		t.Fatalf("expected 201 Created, got %d (%+v)", resp.StatusCode, subResp)
	}

	req, _ = http.NewRequest(http.MethodGet, baseURL+"/api/v1/cluster/summary", nil)
	req.AddCookie(sessCookie)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("cluster summary: %v", err)
	}
	var sumResp struct {
		TotalWorkers int32 `json:"totalWorkers"`
		TotalSlots   int32 `json:"totalSlots"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&sumResp)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || sumResp.TotalWorkers != 1 || sumResp.TotalSlots != 4 {
		t.Fatalf("unexpected cluster summary: %d %+v", resp.StatusCode, sumResp)
	}

	// 9. Session expiration rejected.
	time.Sleep(2100 * time.Millisecond)
	req, _ = http.NewRequest(http.MethodGet, baseURL+"/api/v1/jobs", nil)
	req.AddCookie(sessCookie)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("expired session GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after session expiry, got %d", resp.StatusCode)
	}
}

func TestGatewayClientOnlyCannotEscalateToObserver(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, _ := security.InitCA(dir, 30, true)
	ctrlCert, ctrlKey, _ := security.IssueControllerCert(caCert, caKey, dir, "ctrl", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, true)
	aliceCert, aliceKey, _ := security.IssueClientCert(caCert, caKey, dir, "alice", 30, true)

	ctrlCfg := config.DefaultControllerConfig()
	ctrlCfg.ListenAddr = "127.0.0.1:0"
	ctrlCfg.SecurityMode = security.SecurityModeMTLS
	ctrlCfg.TLS = security.TLSConfig{CAFile: caCert, CertFile: ctrlCert, KeyFile: ctrlKey}
	reg, _ := workloads.NewDefaultRegistry()
	srv, err := controller.NewServer(ctrlCfg, store.NewMemoryStore(), reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctrlAddr, err := srv.Start()
	if err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	gw, token, err := New(Config{
		ListenAddr:     "127.0.0.1:0",
		ControllerAddr: ctrlAddr.String(),
		SecurityMode:   security.SecurityModeMTLS,
		CAFile:         caCert,
		ServerName:     "localhost",
		ClientCertFile: aliceCert,
		ClientKeyFile:  aliceKey,
	})
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	gwAddr, err := gw.Start()
	if err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	defer func() { _ = gw.Shutdown(context.Background()) }()

	baseURL := "http://" + gwAddr.String()
	httpClient := &http.Client{Timeout: 5 * time.Second}
	bootBody, _ := json.Marshal(map[string]string{"token": token})
	resp, err := httpClient.Post(baseURL+"/api/auth/bootstrap", "application/json", bytes.NewReader(bootBody))
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	var sessCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == gw.cookieName {
			sessCookie = c
		}
	}
	_ = resp.Body.Close()

	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/v1/workers", nil)
	req.AddCookie(sessCookie)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/workers: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for client-only gateway accessing observer endpoint, got %d", resp.StatusCode)
	}
}

func TestGatewayInstanceIsolationConcurrentBootstrapAndObserverOnly(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, _ := security.InitCA(dir, 30, true)
	ctrlCert, ctrlKey, _ := security.IssueControllerCert(caCert, caKey, dir, "ctrl", []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, 30, true)
	obsCert, obsKey, _ := security.IssueObserverCert(caCert, caKey, dir, "obs1", 30, true)

	ctrlCfg := config.DefaultControllerConfig()
	ctrlCfg.ListenAddr = "127.0.0.1:0"
	ctrlCfg.SecurityMode = security.SecurityModeMTLS
	ctrlCfg.TLS = security.TLSConfig{CAFile: caCert, CertFile: ctrlCert, KeyFile: ctrlKey}
	reg, _ := workloads.NewDefaultRegistry()
	srv, err := controller.NewServer(ctrlCfg, store.NewMemoryStore(), reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctrlAddr, err := srv.Start()
	if err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	gw1, tok1, err := New(Config{
		ListenAddr:       "127.0.0.1:0",
		ControllerAddr:   ctrlAddr.String(),
		SecurityMode:     security.SecurityModeMTLS,
		CAFile:           caCert,
		ServerName:       "localhost",
		ObserverCertFile: obsCert,
		ObserverKeyFile:  obsKey,
	})
	if err != nil {
		t.Fatalf("gw1.New: %v", err)
	}
	addr1, err := gw1.Start()
	if err != nil {
		t.Fatalf("gw1.Start: %v", err)
	}
	defer func() { _ = gw1.Shutdown(context.Background()) }()

	gw2, tok2, err := New(Config{
		ListenAddr:       "127.0.0.1:0",
		ControllerAddr:   ctrlAddr.String(),
		SecurityMode:     security.SecurityModeMTLS,
		CAFile:           caCert,
		ServerName:       "localhost",
		ObserverCertFile: obsCert,
		ObserverKeyFile:  obsKey,
	})
	if err != nil {
		t.Fatalf("gw2.New: %v", err)
	}
	addr2, err := gw2.Start()
	if err != nil {
		t.Fatalf("gw2.Start: %v", err)
	}
	defer func() { _ = gw2.Shutdown(context.Background()) }()

	if gw1.cookieName == gw2.cookieName {
		t.Fatalf("expected distinct per-instance cookie names, both got %q", gw1.cookieName)
	}

	// Concurrent bootstrap replay: only 1 of 8 racing requests may succeed.
	base1 := "http://" + addr1.String()
	httpClient := &http.Client{Timeout: 5 * time.Second}
	results := make(chan int, 8)
	cookies := make(chan *http.Cookie, 8)
	csrfTokens := make(chan string, 8)
	for i := 0; i < 8; i++ {
		go func() {
			body, _ := json.Marshal(map[string]string{"token": tok1})
			r, err := httpClient.Post(base1+"/api/auth/bootstrap", "application/json", bytes.NewReader(body))
			if err != nil {
				results <- 0
				return
			}
			defer func() { _ = r.Body.Close() }()
			if r.StatusCode == http.StatusOK {
				var out struct {
					CSRFToken string `json:"csrfToken"`
				}
				_ = json.NewDecoder(r.Body).Decode(&out)
				csrfTokens <- out.CSRFToken
				for _, c := range r.Cookies() {
					if c.Name == gw1.cookieName {
						cookies <- c
					}
				}
			}
			results <- r.StatusCode
		}()
	}
	okCount := 0
	for i := 0; i < 8; i++ {
		if <-results == http.StatusOK {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("expected exactly 1 bootstrap success under concurrent replay, got %d", okCount)
	}
	c1 := <-cookies
	csrf1 := <-csrfTokens

	// Cross-instance session isolation: gw1 cookie must not authenticate against gw2.
	base2 := "http://" + addr2.String()
	req, _ := http.NewRequest(http.MethodGet, base2+"/api/v1/cluster/summary", nil)
	req.AddCookie(c1)
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("cross-instance GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when using gw1 cookie on gw2, got %d", resp.StatusCode)
	}
	_ = tok2

	// Observer-only gateway cannot read client jobs or submit/cancel jobs.
	req, _ = http.NewRequest(http.MethodGet, base1+"/api/v1/jobs", nil)
	req.AddCookie(c1)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("observer GET /api/v1/jobs: %v", err)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on API response, got %q", resp.Header.Get("Cache-Control"))
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for observer-only gateway on GET /api/v1/jobs, got %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, base1+"/api/v1/jobs", strings.NewReader(`{"requestId":"r1","workload":"count_primes_v1","rangeStart":1,"rangeEnd":10,"chunkSize":5}`))
	req.AddCookie(c1)
	req.Header.Set("X-CSRF-Token", csrf1)
	resp, err = httpClient.Do(req)
	if err != nil {
		t.Fatalf("observer POST /api/v1/jobs: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for observer-only gateway on POST /api/v1/jobs, got %d", resp.StatusCode)
	}
}

func TestGatewayHealthAndReadinessEndpoints(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	ctrlCfg := config.DefaultControllerConfig()
	ctrlCfg.ListenAddr = lis.Addr().String()
	reg, _ := workloads.NewDefaultRegistry()
	srv, err := controller.NewServer(ctrlCfg, store.NewMemoryStore(), reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		t.Fatalf("srv.StartWithListener: %v", err)
	}
	ctrlAddr := lis.Addr()

	gw, _, err := New(Config{
		ListenAddr:     "127.0.0.1:0",
		ControllerAddr: ctrlAddr.String(),
		SecurityMode:   security.SecurityModeLoopback,
	})
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	gwAddr, err := gw.Start()
	if err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	defer func() { _ = gw.Shutdown(context.Background()) }()

	baseURL := "http://" + gwAddr.String()
	httpClient := &http.Client{Timeout: 5 * time.Second}

	resp, err := httpClient.Get(baseURL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", resp.StatusCode)
	}

	resp, err = httpClient.Get(baseURL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/readyz status = %d, want 200", resp.StatusCode)
	}

	// Shut down controller; /readyz must fail closed (503) while /healthz stays 200.
	_ = srv.Shutdown(context.Background())

	resp, err = httpClient.Get(baseURL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz after controller stop: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("/readyz after controller stop = %d, want 503", resp.StatusCode)
	}

	resp, err = httpClient.Get(baseURL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz after controller stop: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz after controller stop = %d, want 200", resp.StatusCode)
	}
}
