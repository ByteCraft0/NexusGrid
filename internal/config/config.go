package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/security"
)

const (
	// DefaultListenAddr restricts initial controller networking to loopback only.
	DefaultListenAddr = "127.0.0.1:9090"

	// DefaultLeaseDuration is the initial task lease duration.
	DefaultLeaseDuration = 15 * time.Second

	// DefaultRenewalInterval is the initial worker lease renewal interval.
	DefaultRenewalInterval = 5 * time.Second

	// DefaultAttemptDeadline is the maximum total duration allowed for a single task attempt.
	DefaultAttemptDeadline = 60 * time.Second

	// DefaultMaxAttempts is the maximum number of execution attempts per task.
	DefaultMaxAttempts = 3

	// MaxAllowedAttempts caps configurable retry attempts to prevent unbounded retries.
	MaxAllowedAttempts = 10

	// MaxRetryDelay caps any single retry backoff duration to prevent overflow and unbounded waits.
	MaxRetryDelay = 1 * time.Hour

	// DefaultHeartbeatInterval is the worker session heartbeat interval.
	DefaultHeartbeatInterval = 5 * time.Second

	// DefaultNoWorkRetryDelay is the backoff delay when no compatible tasks are available.
	DefaultNoWorkRetryDelay = 1 * time.Second

	// DefaultSessionTimeout is the inactivity duration after which a worker session becomes ineligible.
	DefaultSessionTimeout = 15 * time.Second

	// DefaultCallTimeout is the default deadline applied to individual gRPC RPCs.
	DefaultCallTimeout = 5 * time.Second

	// DefaultShutdownTimeout bounds graceful controller/worker shutdown.
	DefaultShutdownTimeout = 5 * time.Second

	// DefaultMaxMessageSize bounds gRPC inbound/outbound message sizes (4 MiB).
	DefaultMaxMessageSize = 4 * 1024 * 1024

	// DefaultMaxJobs bounds concurrent/retained jobs in the volatile MemoryStore.
	DefaultMaxJobs = 1000

	// DefaultMaxTotalTasks bounds total tasks retained in the volatile MemoryStore.
	DefaultMaxTotalTasks = 100000

	// DefaultMaxWorkers bounds registered worker sessions in the registry.
	DefaultMaxWorkers = 256

	// DefaultMaxSlotsPerWorker bounds advertised execution slots per worker.
	DefaultMaxSlotsPerWorker = 64

	// ProfileDevelopment permits MemoryStore and explicit loopback operation.
	ProfileDevelopment = "development"

	// ProfileProduction enforces PostgreSQL persistence, explicit mTLS, and fail-closed validation.
	ProfileProduction = "production"

	// EnvProfile selects the deployment profile (development or production).
	EnvProfile = "NEXUSGRID_PROFILE"

	// EnvListenAddr overrides the default controller listen address.
	EnvListenAddr = "NEXUSGRID_LISTEN_ADDR"

	// EnvStoreBackend selects the backing store backend (memory or postgres).
	EnvStoreBackend = "NEXUSGRID_STORE_BACKEND"

	// StoreBackendMemory selects the volatile in-memory store.
	StoreBackendMemory = "memory"

	// StoreBackendPostgres selects the durable PostgreSQL store.
	StoreBackendPostgres = "postgres"

	// EnvDatabaseURL is the environment variable supplying the PostgreSQL connection string.
	EnvDatabaseURL = "NEXUSGRID_DATABASE_URL"

	// EnvTestDatabaseURL is the environment variable supplying the PostgreSQL test connection string.
	EnvTestDatabaseURL = "NEXUSGRID_TEST_DATABASE_URL"

	// DefaultDBMaxConns bounds the pgxpool connection pool size.
	DefaultDBMaxConns int32 = 16

	// DefaultDBMinConns keeps a small warm pool of PostgreSQL connections.
	DefaultDBMinConns int32 = 2

	// DefaultDBMaxConnLifetime bounds connection lifetime in the pool.
	DefaultDBMaxConnLifetime = 30 * time.Minute

	// DefaultDBMaxConnIdleTime bounds idle connection lifetime in the pool.
	DefaultDBMaxConnIdleTime = 5 * time.Minute

	// DefaultDBConnectTimeout bounds PostgreSQL connection establishment.
	DefaultDBConnectTimeout = 5 * time.Second

	// DefaultDBQueryTimeout bounds individual PostgreSQL queries.
	DefaultDBQueryTimeout = 5 * time.Second

	// DefaultDBTxTimeout bounds PostgreSQL transactions.
	DefaultDBTxTimeout = 10 * time.Second

	// DefaultMaxConcurrentStreams bounds per-connection HTTP/2 gRPC streams.
	DefaultMaxConcurrentStreams uint32 = 128

	// DefaultMaxConcurrentRequests bounds total in-flight RPCs on the controller.
	DefaultMaxConcurrentRequests = 256
)

// DefaultRetryDelays returns the default backoff delays between failed attempts.
func DefaultRetryDelays() []time.Duration {
	return []time.Duration{1 * time.Second, 2 * time.Second}
}

// LeaseConfig defines timing boundaries for task leases and execution attempts.
type LeaseConfig struct {
	LeaseDuration   time.Duration
	RenewalInterval time.Duration
	AttemptDeadline time.Duration
}

// DefaultLeaseConfig returns the planned Phase 00 local prototype lease defaults.
func DefaultLeaseConfig() LeaseConfig {
	return LeaseConfig{
		LeaseDuration:   DefaultLeaseDuration,
		RenewalInterval: DefaultRenewalInterval,
		AttemptDeadline: DefaultAttemptDeadline,
	}
}

// Validate ensures all lease durations are positive and properly ordered.
func (c LeaseConfig) Validate() error {
	if c.LeaseDuration <= 0 {
		return errors.New("lease duration must be positive")
	}
	if c.RenewalInterval <= 0 {
		return errors.New("renewal interval must be positive")
	}
	if c.AttemptDeadline <= 0 {
		return errors.New("attempt deadline must be positive")
	}
	if c.RenewalInterval >= c.LeaseDuration {
		return fmt.Errorf("renewal interval (%s) must be shorter than lease duration (%s)", c.RenewalInterval, c.LeaseDuration)
	}
	if c.AttemptDeadline < c.LeaseDuration {
		return fmt.Errorf("attempt deadline (%s) must be >= lease duration (%s)", c.AttemptDeadline, c.LeaseDuration)
	}
	return nil
}

// RetryPolicy defines attempt limits and backoff delays for failed tasks.
type RetryPolicy struct {
	MaxAttempts int
	RetryDelays []time.Duration
}

// DefaultRetryPolicy returns the planned Phase 00 retry policy defaults.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: DefaultMaxAttempts,
		RetryDelays: DefaultRetryDelays(),
	}
}

// Validate ensures attempt limits and retry delays are consistent, bounded, and positive.
func (p RetryPolicy) Validate() error {
	if p.MaxAttempts < 1 {
		return errors.New("max attempts must be at least 1")
	}
	if p.MaxAttempts > MaxAllowedAttempts {
		return fmt.Errorf("max attempts (%d) must not exceed %d", p.MaxAttempts, MaxAllowedAttempts)
	}
	expectedDelays := p.MaxAttempts - 1
	if len(p.RetryDelays) != expectedDelays {
		return fmt.Errorf("retry delays length (%d) must equal max_attempts - 1 (%d)", len(p.RetryDelays), expectedDelays)
	}
	for i, d := range p.RetryDelays {
		if d <= 0 {
			return fmt.Errorf("retry delay[%d] (%s) must be positive", i, d)
		}
		if d > MaxRetryDelay {
			return fmt.Errorf("retry delay[%d] (%s) must not exceed %s", i, d, MaxRetryDelay)
		}
	}
	return nil
}

// DelayForAttempt returns the deterministic backoff delay after failedAttemptNumber (1-based).
// It returns (0, false) if the attempt budget is exhausted.
func (p RetryPolicy) DelayForAttempt(failedAttemptNumber int32) (time.Duration, bool) {
	if failedAttemptNumber < 1 || int(failedAttemptNumber) >= p.MaxAttempts {
		return 0, false
	}
	idx := int(failedAttemptNumber - 1)
	if idx < 0 || idx >= len(p.RetryDelays) {
		return 0, false
	}
	return p.RetryDelays[idx], true
}

// NextRetryAt computes the authoritative retry-ready timestamp from now for a failed attempt.
// Returns (zero, false) if the attempt budget is exhausted.
func (p RetryPolicy) NextRetryAt(now time.Time, failedAttemptNumber int32) (time.Time, bool) {
	delay, ok := p.DelayForAttempt(failedAttemptNumber)
	if !ok {
		return time.Time{}, false
	}
	utcNow := now.UTC()
	next := utcNow.Add(delay)
	if next.Before(utcNow) {
		return time.Time{}, false
	}
	return next, true
}

// DatabaseConfig defines PostgreSQL connection pool and timeout settings.
type DatabaseConfig struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	ConnectTimeout  time.Duration
	QueryTimeout    time.Duration
	TxTimeout       time.Duration
}

// DefaultDatabaseConfig returns bounded defaults for PostgreSQL connections.
func DefaultDatabaseConfig() DatabaseConfig {
	return DatabaseConfig{
		MaxConns:        DefaultDBMaxConns,
		MinConns:        DefaultDBMinConns,
		MaxConnLifetime: DefaultDBMaxConnLifetime,
		MaxConnIdleTime: DefaultDBMaxConnIdleTime,
		ConnectTimeout:  DefaultDBConnectTimeout,
		QueryTimeout:    DefaultDBQueryTimeout,
		TxTimeout:       DefaultDBTxTimeout,
	}
}

// Validate checks that the PostgreSQL connection URL and pool/timeout bounds are valid
// without ever embedding credentials in returned errors.
func (d DatabaseConfig) Validate() error {
	raw := strings.TrimSpace(d.URL)
	if raw == "" {
		return fmt.Errorf("database URL is required (set %s)", EnvDatabaseURL)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("malformed database URL")
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return fmt.Errorf("unsupported database URL scheme %q (expected postgres or postgresql)", u.Scheme)
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return errors.New("database URL must specify a host")
	}
	if strings.TrimSpace(strings.TrimPrefix(u.Path, "/")) == "" {
		return errors.New("database URL must specify a database name")
	}
	if d.MaxConns <= 0 {
		return errors.New("database max_conns must be positive")
	}
	if d.MinConns < 0 || d.MinConns > d.MaxConns {
		return errors.New("database min_conns must be between 0 and max_conns")
	}
	if d.ConnectTimeout <= 0 || d.QueryTimeout <= 0 || d.TxTimeout <= 0 {
		return errors.New("database timeouts must be positive")
	}
	if d.MaxConnLifetime < 0 || d.MaxConnIdleTime < 0 {
		return errors.New("database connection lifetimes must not be negative")
	}
	return nil
}

// SanitizeDatabaseURL redacts any password in a PostgreSQL URL for safe logging.
func SanitizeDatabaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" {
		return "<redacted>"
	}
	if u.User != nil {
		username := u.User.Username()
		if _, hasPass := u.User.Password(); hasPass {
			u.User = url.UserPassword(username, "REDACTED")
		}
	}
	return u.String()
}

// ControllerConfig holds the controller configuration boundaries.
type ControllerConfig struct {
	Profile               string
	ListenAddr            string
	SecurityMode          security.SecurityMode
	TLS                   security.TLSConfig
	StoreBackend          string
	Database              DatabaseConfig
	HeartbeatInterval     time.Duration
	NoWorkRetryDelay      time.Duration
	SessionTimeout        time.Duration
	CallTimeout           time.Duration
	ShutdownTimeout       time.Duration
	MaxMessageSize        int
	MaxConcurrentStreams  uint32
	MaxConcurrentRequests int
	MaxJobs               int
	MaxTotalTasks         int
	MaxWorkers            int
	MaxSlotsPerWorker     int
	Lease                 LeaseConfig
	Retry                 RetryPolicy
}

// DefaultControllerConfig returns a valid loopback-only controller configuration.
func DefaultControllerConfig() ControllerConfig {
	return ControllerConfig{
		Profile:               ProfileDevelopment,
		ListenAddr:            DefaultListenAddr,
		SecurityMode:          security.SecurityModeLoopback,
		StoreBackend:          StoreBackendMemory,
		Database:              DefaultDatabaseConfig(),
		HeartbeatInterval:     DefaultHeartbeatInterval,
		NoWorkRetryDelay:      DefaultNoWorkRetryDelay,
		SessionTimeout:        DefaultSessionTimeout,
		CallTimeout:           DefaultCallTimeout,
		ShutdownTimeout:       DefaultShutdownTimeout,
		MaxMessageSize:        DefaultMaxMessageSize,
		MaxConcurrentStreams:  DefaultMaxConcurrentStreams,
		MaxConcurrentRequests: DefaultMaxConcurrentRequests,
		MaxJobs:               DefaultMaxJobs,
		MaxTotalTasks:         DefaultMaxTotalTasks,
		MaxWorkers:            DefaultMaxWorkers,
		MaxSlotsPerWorker:     DefaultMaxSlotsPerWorker,
		Lease:                 DefaultLeaseConfig(),
		Retry:                 DefaultRetryPolicy(),
	}
}

// NormalizedProfile returns the canonical deployment profile name or an error if unrecognized.
func (c ControllerConfig) NormalizedProfile() (string, error) {
	p := strings.ToLower(strings.TrimSpace(c.Profile))
	switch p {
	case "", "dev", ProfileDevelopment:
		return ProfileDevelopment, nil
	case "prod", ProfileProduction:
		return ProfileProduction, nil
	default:
		return "", fmt.Errorf("unsupported profile %q (expected %q or %q)", c.Profile, ProfileDevelopment, ProfileProduction)
	}
}

// EffectiveSecurityMode resolves the controller security mode from explicit configuration and TLS paths.
func (c ControllerConfig) EffectiveSecurityMode() security.SecurityMode {
	if c.SecurityMode != "" {
		return c.SecurityMode
	}
	if c.TLS.HasAnyPath() {
		return security.SecurityModeMTLS
	}
	return security.SecurityModeLoopback
}

// Validate checks networking boundaries, deployment profile, security mode, store backend, intervals, resource limits, lease configuration, and retry policy.
func (c ControllerConfig) Validate() error {
	profile, err := c.NormalizedProfile()
	if err != nil {
		return err
	}
	mode := c.EffectiveSecurityMode()
	if profile == ProfileProduction {
		if c.SecurityMode != security.SecurityModeMTLS {
			return fmt.Errorf("production profile requires explicit security_mode=%q (got %q)", security.SecurityModeMTLS, c.SecurityMode)
		}
		if c.StoreBackend != StoreBackendPostgres {
			return fmt.Errorf("production profile requires store_backend=%q (got %q)", StoreBackendPostgres, c.StoreBackend)
		}
	}
	switch mode {
	case security.SecurityModeLoopback:
		if err := ValidateLoopbackAddr(c.ListenAddr); err != nil {
			return fmt.Errorf("plaintext loopback mode requires a loopback address: %w", err)
		}
		if c.TLS.HasAnyPath() {
			return errors.New("TLS flags cannot be partially or fully set in loopback mode; use --security-mode mtls")
		}
	case security.SecurityModeMTLS:
		if err := ValidateListenAddr(c.ListenAddr); err != nil {
			return err
		}
		if err := c.TLS.ValidateComplete(); err != nil {
			return fmt.Errorf("invalid mTLS configuration: %w", err)
		}
	default:
		return fmt.Errorf("unsupported security mode %q (expected %q or %q)", mode, security.SecurityModeLoopback, security.SecurityModeMTLS)
	}
	backend := c.StoreBackend
	if backend == "" {
		backend = StoreBackendMemory
	}
	switch backend {
	case StoreBackendMemory:
	case StoreBackendPostgres:
		if err := c.Database.Validate(); err != nil {
			return fmt.Errorf("invalid postgres config: %w", err)
		}
	default:
		return fmt.Errorf("unsupported store backend %q (expected %q or %q)", c.StoreBackend, StoreBackendMemory, StoreBackendPostgres)
	}
	if c.HeartbeatInterval <= 0 {
		return errors.New("heartbeat interval must be positive")
	}
	if c.NoWorkRetryDelay <= 0 {
		return errors.New("no-work retry delay must be positive")
	}
	if c.SessionTimeout <= 0 {
		return errors.New("session timeout must be positive")
	}
	if c.CallTimeout <= 0 {
		return errors.New("call timeout must be positive")
	}
	if c.ShutdownTimeout <= 0 {
		return errors.New("shutdown timeout must be positive")
	}
	if c.MaxMessageSize <= 0 {
		return errors.New("max message size must be positive")
	}
	if c.MaxConcurrentStreams == 0 {
		return errors.New("max concurrent streams must be positive")
	}
	if c.MaxConcurrentRequests <= 0 {
		return errors.New("max concurrent requests must be positive")
	}
	if c.MaxJobs <= 0 || c.MaxTotalTasks <= 0 || c.MaxWorkers <= 0 || c.MaxSlotsPerWorker <= 0 {
		return errors.New("resource limits (max_jobs, max_total_tasks, max_workers, max_slots_per_worker) must be positive")
	}
	if err := c.Lease.Validate(); err != nil {
		return fmt.Errorf("invalid lease config: %w", err)
	}
	if err := c.Retry.Validate(); err != nil {
		return fmt.Errorf("invalid retry policy: %w", err)
	}
	return nil
}

// ValidateListenAddr ensures addr uses a valid port (0-65535) suitable for TCP listening.
func ValidateListenAddr(addr string) error {
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("invalid port in %q", addr)
	}
	return nil
}

// ValidateRemoteAddr ensures addr is a valid non-empty host:port for dialing a remote controller.
func ValidateRemoteAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid controller address %q: %w", addr, err)
	}
	if strings.TrimSpace(host) == "" {
		return fmt.Errorf("controller address %q must include a host", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid port in %q", addr)
	}
	return nil
}

// ValidateLoopbackAddr ensures addr uses a valid port and a loopback host (rejecting wildcard/non-loopback).
func ValidateLoopbackAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid listen port in %q", addr)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("listen address %q must use a loopback host", addr)
	}
	return nil
}
