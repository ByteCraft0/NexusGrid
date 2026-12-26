// Package gateway implements a loopback-only, session-authenticated HTTP-to-gRPC
// gateway for the NexusGrid React dashboard.
package gateway

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

const (
	sessionCookieName   = "nexusgrid_session"
	defaultSessionTTL   = 8 * time.Hour
	defaultBootstrapTTL = 15 * time.Minute
	defaultRPCTimeout   = 10 * time.Second
	maxJSONBodyBytes    = 64 * 1024
	maxSessions         = 64
	maxConcurrentReqs   = 64
)

// Config configures the browser-facing HTTP gateway.
type Config struct {
	ListenAddr           string
	ControllerAddr       string
	SecurityMode         security.SecurityMode
	CAFile               string
	ServerName           string
	ClientCertFile       string
	ClientKeyFile        string
	ObserverCertFile     string
	ObserverKeyFile      string
	StaticDir            string
	AllowNonLoopbackBind bool
	BootstrapTTL         time.Duration
	SessionTTL           time.Duration
	RPCTimeout           time.Duration
}

// Validate checks that Config is safe for loopback-only operation.
func (c *Config) Validate() error {
	if c.ListenAddr == "" {
		c.ListenAddr = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(c.ListenAddr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", c.ListenAddr, err)
	}
	if !c.AllowNonLoopbackBind && !isLoopbackHost(host) {
		return fmt.Errorf("gateway must bind to a loopback address, got %q", host)
	}
	if c.ControllerAddr == "" {
		return errors.New("controller address is required")
	}
	if _, _, err := net.SplitHostPort(c.ControllerAddr); err != nil {
		return fmt.Errorf("invalid controller address %q: %w", c.ControllerAddr, err)
	}
	if c.SecurityMode == "" {
		c.SecurityMode = security.SecurityModeMTLS
	}
	if c.SecurityMode != security.SecurityModeMTLS && c.SecurityMode != security.SecurityModeLoopback {
		return fmt.Errorf("unsupported security mode %q", c.SecurityMode)
	}
	if c.SecurityMode == security.SecurityModeMTLS {
		if c.CAFile == "" {
			return errors.New("CA file is required in mtls mode")
		}
		if (c.ClientCertFile == "") != (c.ClientKeyFile == "") {
			return errors.New("client cert and key must both be provided")
		}
		if (c.ObserverCertFile == "") != (c.ObserverKeyFile == "") {
			return errors.New("observer cert and key must both be provided")
		}
		if c.ClientCertFile == "" && c.ObserverCertFile == "" {
			return errors.New("at least one client or observer certificate pair is required in mtls mode")
		}
	}
	if c.BootstrapTTL <= 0 {
		c.BootstrapTTL = defaultBootstrapTTL
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = defaultSessionTTL
	}
	if c.RPCTimeout <= 0 {
		c.RPCTimeout = defaultRPCTimeout
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type sessionRecord struct {
	id        string
	csrfToken string
	expiresAt time.Time
}

// Gateway serves the NexusGrid SPA and authenticated JSON management API.
type Gateway struct {
	cfg Config

	clientConn   *grpc.ClientConn
	observerConn *grpc.ClientConn
	jobClient    nexusv1.JobServiceClient
	clientMgmt   nexusv1.ManagementServiceClient
	observerMgmt nexusv1.ManagementServiceClient

	mu            sync.Mutex
	bootstrapHash []byte
	bootstrapExp  time.Time
	bootstrapUsed bool
	sessions      map[string]sessionRecord
	sem           chan struct{}

	httpServer   *http.Server
	listener     net.Listener
	allowedHosts map[string]struct{}
	cookieName   string
}

// New constructs a Gateway with validated upstream gRPC connections and a fresh bootstrap secret.
// The returned bootstrapToken is single-use and must be exchanged via POST /api/auth/bootstrap.
func New(cfg Config) (*Gateway, string, error) {
	if err := cfg.Validate(); err != nil {
		return nil, "", err
	}

	g := &Gateway{
		cfg:          cfg,
		sessions:     make(map[string]sessionRecord),
		sem:          make(chan struct{}, maxConcurrentReqs),
		allowedHosts: make(map[string]struct{}),
	}

	if err := g.dialUpstreams(); err != nil {
		g.CloseUpstreams()
		return nil, "", err
	}

	cookieSuffix, err := randomHex(4)
	if err != nil {
		g.CloseUpstreams()
		return nil, "", fmt.Errorf("generate session cookie suffix: %w", err)
	}
	g.cookieName = sessionCookieName + "_" + cookieSuffix

	tok, err := randomHex(32)
	if err != nil {
		g.CloseUpstreams()
		return nil, "", fmt.Errorf("generate bootstrap token: %w", err)
	}
	g.bootstrapHash = []byte(tok)
	g.bootstrapExp = time.Now().UTC().Add(cfg.BootstrapTTL)

	mux := http.NewServeMux()
	g.registerRoutes(mux)

	g.httpServer = &http.Server{
		Handler:           g.securityMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	return g, tok, nil
}

func (g *Gateway) dialUpstreams() error {
	switch g.cfg.SecurityMode {
	case security.SecurityModeLoopback:
		host, _, _ := net.SplitHostPort(g.cfg.ControllerAddr)
		if !isLoopbackHost(host) {
			return fmt.Errorf("loopback security mode requires loopback controller address, got %q", host)
		}
		conn, err := grpc.NewClient(g.cfg.ControllerAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return fmt.Errorf("dial loopback controller: %w", err)
		}
		g.clientConn = conn
		g.jobClient = nexusv1.NewJobServiceClient(conn)
		g.clientMgmt = nexusv1.NewManagementServiceClient(conn)
		g.observerMgmt = nexusv1.NewManagementServiceClient(conn)
		return nil

	case security.SecurityModeMTLS:
		if g.cfg.ClientCertFile != "" {
			tlsCfg, _, err := security.LoadClientTLSConfig(security.TLSConfig{
				CAFile:     g.cfg.CAFile,
				CertFile:   g.cfg.ClientCertFile,
				KeyFile:    g.cfg.ClientKeyFile,
				ServerName: g.cfg.ServerName,
			}, security.RoleClient, "")
			if err != nil {
				return fmt.Errorf("load client TLS config: %w", err)
			}
			conn, err := grpc.NewClient(g.cfg.ControllerAddr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
			if err != nil {
				return fmt.Errorf("dial controller (client): %w", err)
			}
			g.clientConn = conn
			g.jobClient = nexusv1.NewJobServiceClient(conn)
			g.clientMgmt = nexusv1.NewManagementServiceClient(conn)
		}
		if g.cfg.ObserverCertFile != "" {
			tlsCfg, _, err := security.LoadClientTLSConfig(security.TLSConfig{
				CAFile:     g.cfg.CAFile,
				CertFile:   g.cfg.ObserverCertFile,
				KeyFile:    g.cfg.ObserverKeyFile,
				ServerName: g.cfg.ServerName,
			}, security.RoleObserver, "")
			if err != nil {
				return fmt.Errorf("load observer TLS config: %w", err)
			}
			conn, err := grpc.NewClient(g.cfg.ControllerAddr, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
			if err != nil {
				return fmt.Errorf("dial controller (observer): %w", err)
			}
			g.observerConn = conn
			g.observerMgmt = nexusv1.NewManagementServiceClient(conn)
		}
		return nil
	default:
		return fmt.Errorf("unsupported security mode %q", g.cfg.SecurityMode)
	}
}

// CloseUpstreams closes upstream gRPC connections.
func (g *Gateway) CloseUpstreams() {
	if g.clientConn != nil {
		_ = g.clientConn.Close()
	}
	if g.observerConn != nil {
		_ = g.observerConn.Close()
	}
}

// Start binds the loopback HTTP listener and starts serving requests.
func (g *Gateway) Start() (net.Addr, error) {
	ln, err := net.Listen("tcp", g.cfg.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen %q: %w", g.cfg.ListenAddr, err)
	}
	g.listener = ln

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	g.allowedHosts[net.JoinHostPort("127.0.0.1", port)] = struct{}{}
	g.allowedHosts[net.JoinHostPort("localhost", port)] = struct{}{}
	g.allowedHosts[net.JoinHostPort("::1", port)] = struct{}{}

	go func() {
		_ = g.httpServer.Serve(ln)
	}()
	return ln.Addr(), nil
}

// Shutdown gracefully stops the HTTP server and closes upstream gRPC connections.
func (g *Gateway) Shutdown(ctx context.Context) error {
	var err error
	if g.httpServer != nil {
		err = g.httpServer.Shutdown(ctx)
	}
	g.CloseUpstreams()
	return err
}

func (g *Gateway) handleLiveness(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":    "ok",
		"component": "gateway",
	})
}

func (g *Gateway) handleReadiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	var mgmt nexusv1.ManagementServiceClient
	switch {
	case g.observerMgmt != nil:
		mgmt = g.observerMgmt
	case g.clientMgmt != nil:
		mgmt = g.clientMgmt
	}
	if mgmt == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status":    "not_ready",
			"component": "gateway",
		})
		return
	}
	if _, err := mgmt.GetControllerInfo(ctx, &nexusv1.GetControllerInfoRequest{}); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status":    "not_ready",
			"component": "gateway",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":    "ready",
		"component": "gateway",
	})
}

func (g *Gateway) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case g.sem <- struct{}{}:
			defer func() { <-g.sem }()
		default:
			writeJSONError(w, http.StatusServiceUnavailable, "gateway busy")
			return
		}

		// Strict Host header validation (DNS rebinding protection).
		if _, ok := g.allowedHosts[r.Host]; !ok {
			writeJSONError(w, http.StatusForbidden, "invalid host header")
			return
		}

		// Strict Origin validation when Origin header is present.
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				writeJSONError(w, http.StatusForbidden, "invalid origin")
				return
			}
			if _, ok := g.allowedHosts[u.Host]; !ok {
				writeJSONError(w, http.StatusForbidden, "cross-origin request rejected")
				return
			}
		}

		// Security headers on all responses.
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")

		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}

		next.ServeHTTP(w, r)
	})
}

func (g *Gateway) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", g.handleLiveness)
	mux.HandleFunc("GET /readyz", g.handleReadiness)
	mux.HandleFunc("GET /api/health", g.handleHealth)
	mux.HandleFunc("POST /api/auth/bootstrap", g.handleBootstrap)
	mux.HandleFunc("GET /api/auth/session", g.handleSessionStatus)
	mux.HandleFunc("POST /api/auth/logout", g.requireAuth(true, g.handleLogout))

	mux.HandleFunc("GET /api/v1/controller-info", g.requireAuth(false, g.handleControllerInfo))
	mux.HandleFunc("GET /api/v1/jobs", g.requireAuth(false, g.handleListJobs))
	mux.HandleFunc("POST /api/v1/jobs", g.requireAuth(true, g.handleSubmitJob))
	mux.HandleFunc("GET /api/v1/jobs/{id}", g.requireAuth(false, g.handleGetJob))
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", g.requireAuth(true, g.handleCancelJob))
	mux.HandleFunc("GET /api/v1/activity/client", g.requireAuth(false, g.handleClientActivity))

	mux.HandleFunc("GET /api/v1/cluster/summary", g.requireAuth(false, g.handleClusterSummary))
	mux.HandleFunc("GET /api/v1/workers", g.requireAuth(false, g.handleListWorkers))
	mux.HandleFunc("GET /api/v1/workers/{id}", g.requireAuth(false, g.handleGetWorker))
	mux.HandleFunc("GET /api/v1/activity/cluster", g.requireAuth(false, g.handleClusterActivity))

	if g.cfg.StaticDir != "" {
		mux.HandleFunc("/", g.handleStatic)
	}
}

func (g *Gateway) requireAuth(requireCSRF bool, next func(http.ResponseWriter, *http.Request, sessionRecord)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(g.cookieName)
		if err != nil || cookie.Value == "" {
			writeJSONError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		g.mu.Lock()
		sess, ok := g.sessions[cookie.Value]
		now := time.Now().UTC()
		if ok && now.After(sess.expiresAt) {
			delete(g.sessions, cookie.Value)
			ok = false
		}
		g.mu.Unlock()

		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "session invalid or expired")
			return
		}

		if requireCSRF {
			csrf := r.Header.Get("X-CSRF-Token")
			if csrf == "" || subtle.ConstantTimeCompare([]byte(csrf), []byte(sess.csrfToken)) != 1 {
				writeJSONError(w, http.StatusForbidden, "invalid CSRF token")
				return
			}
		}

		next(w, r, sess)
	}
}

func (g *Gateway) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}

	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if clean == "." {
		clean = "index.html"
	}
	// Reject dotfiles and path traversal.
	for _, seg := range strings.Split(filepath.ToSlash(clean), "/") {
		if strings.HasPrefix(seg, ".") || seg == ".." {
			writeJSONError(w, http.StatusNotFound, "not found")
			return
		}
	}

	target := filepath.Join(g.cfg.StaticDir, clean)
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		// SPA fallback to index.html for client-side routes.
		target = filepath.Join(g.cfg.StaticDir, "index.html")
	}
	http.ServeFile(w, r, target)
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected trailing JSON content")
	}
	return nil
}

func mapGRPCErrorToHTTP(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		writeJSONError(w, http.StatusBadGateway, "controller request failed")
		return
	}
	switch st.Code() {
	case codes.InvalidArgument:
		writeJSONError(w, http.StatusBadRequest, st.Message())
	case codes.Unauthenticated:
		writeJSONError(w, http.StatusUnauthorized, "controller authentication failed")
	case codes.PermissionDenied:
		writeJSONError(w, http.StatusForbidden, st.Message())
	case codes.NotFound:
		writeJSONError(w, http.StatusNotFound, st.Message())
	case codes.AlreadyExists, codes.FailedPrecondition:
		writeJSONError(w, http.StatusConflict, st.Message())
	case codes.DeadlineExceeded:
		writeJSONError(w, http.StatusGatewayTimeout, "controller request timed out")
	case codes.Unavailable:
		writeJSONError(w, http.StatusServiceUnavailable, "controller unavailable")
	case codes.ResourceExhausted:
		writeJSONError(w, http.StatusTooManyRequests, "controller capacity limit reached")
	default:
		writeJSONError(w, http.StatusBadGateway, "controller error")
	}
}
