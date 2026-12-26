package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/security"
)

func TestDefaultControllerConfig(t *testing.T) {
	cfg := DefaultControllerConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected default config to be valid, got: %v", err)
	}

	if cfg.ListenAddr != "127.0.0.1:9090" {
		t.Fatalf("ListenAddr = %q, want 127.0.0.1:9090", cfg.ListenAddr)
	}
	if cfg.Lease.LeaseDuration != 15*time.Second {
		t.Fatalf("LeaseDuration = %s, want 15s", cfg.Lease.LeaseDuration)
	}
	if cfg.Lease.RenewalInterval != 5*time.Second {
		t.Fatalf("RenewalInterval = %s, want 5s", cfg.Lease.RenewalInterval)
	}
	if cfg.Lease.AttemptDeadline != 60*time.Second {
		t.Fatalf("AttemptDeadline = %s, want 60s", cfg.Lease.AttemptDeadline)
	}
	if cfg.Retry.MaxAttempts != 3 {
		t.Fatalf("MaxAttempts = %d, want 3", cfg.Retry.MaxAttempts)
	}
	if len(cfg.Retry.RetryDelays) != 2 || cfg.Retry.RetryDelays[0] != 1*time.Second || cfg.Retry.RetryDelays[1] != 2*time.Second {
		t.Fatalf("RetryDelays = %v, want [1s 2s]", cfg.Retry.RetryDelays)
	}
}

func TestLeaseConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  LeaseConfig
	}{
		{
			name: "zero lease duration",
			cfg:  LeaseConfig{LeaseDuration: 0, RenewalInterval: 5 * time.Second, AttemptDeadline: 60 * time.Second},
		},
		{
			name: "zero renewal interval",
			cfg:  LeaseConfig{LeaseDuration: 15 * time.Second, RenewalInterval: 0, AttemptDeadline: 60 * time.Second},
		},
		{
			name: "zero attempt deadline",
			cfg:  LeaseConfig{LeaseDuration: 15 * time.Second, RenewalInterval: 5 * time.Second, AttemptDeadline: 0},
		},
		{
			name: "renewal equal to lease",
			cfg:  LeaseConfig{LeaseDuration: 15 * time.Second, RenewalInterval: 15 * time.Second, AttemptDeadline: 60 * time.Second},
		},
		{
			name: "renewal greater than lease",
			cfg:  LeaseConfig{LeaseDuration: 15 * time.Second, RenewalInterval: 20 * time.Second, AttemptDeadline: 60 * time.Second},
		},
		{
			name: "deadline shorter than lease",
			cfg:  LeaseConfig{LeaseDuration: 15 * time.Second, RenewalInterval: 5 * time.Second, AttemptDeadline: 10 * time.Second},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}

func TestRetryPolicyValidation(t *testing.T) {
	if err := (RetryPolicy{MaxAttempts: 1, RetryDelays: nil}).Validate(); err != nil {
		t.Fatalf("expected MaxAttempts=1 with 0 delays to be valid, got: %v", err)
	}

	cases := []struct {
		name   string
		policy RetryPolicy
	}{
		{
			name:   "zero max attempts",
			policy: RetryPolicy{MaxAttempts: 0},
		},
		{
			name:   "mismatched retry delay count",
			policy: RetryPolicy{MaxAttempts: 3, RetryDelays: []time.Duration{1 * time.Second}},
		},
		{
			name:   "non-positive retry delay",
			policy: RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{0}},
		},
		{
			name:   "exceeds max allowed attempts",
			policy: RetryPolicy{MaxAttempts: MaxAllowedAttempts + 1, RetryDelays: make([]time.Duration, MaxAllowedAttempts)},
		},
		{
			name:   "exceeds max retry delay",
			policy: RetryPolicy{MaxAttempts: 2, RetryDelays: []time.Duration{MaxRetryDelay + time.Second}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.policy.Validate(); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}

func TestRetryPolicyDelayAndNextRetryAt(t *testing.T) {
	p := DefaultRetryPolicy()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if d, ok := p.DelayForAttempt(0); ok || d != 0 {
		t.Fatalf("expected (0, false) for attempt 0, got (%s, %v)", d, ok)
	}
	if d, ok := p.DelayForAttempt(1); !ok || d != 1*time.Second {
		t.Fatalf("expected (1s, true) for attempt 1, got (%s, %v)", d, ok)
	}
	if d, ok := p.DelayForAttempt(2); !ok || d != 2*time.Second {
		t.Fatalf("expected (2s, true) for attempt 2, got (%s, %v)", d, ok)
	}
	if d, ok := p.DelayForAttempt(3); ok || d != 0 {
		t.Fatalf("expected (0, false) for exhausted attempt 3, got (%s, %v)", d, ok)
	}

	next, ok := p.NextRetryAt(now, 1)
	if !ok || !next.Equal(now.Add(1*time.Second)) {
		t.Fatalf("expected %s, got %s (ok=%v)", now.Add(1*time.Second), next, ok)
	}
	if _, ok := p.NextRetryAt(now, 3); ok {
		t.Fatal("expected NextRetryAt to return false when budget exhausted")
	}
}

func TestControllerConfigNetworkingBoundaries(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:9090", "192.168.1.10:9090", "invalid", "127.0.0.1:0"} {
		cfg := DefaultControllerConfig()
		cfg.ListenAddr = addr
		if err := cfg.Validate(); err == nil {
			t.Fatalf("expected ListenAddr %q to be rejected", addr)
		}
	}

	for _, addr := range []string{"127.0.0.1:9090", "[::1]:9090", "localhost:9090"} {
		cfg := DefaultControllerConfig()
		cfg.ListenAddr = addr
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected loopback ListenAddr %q to be valid, got: %v", addr, err)
		}
	}
}

func TestStoreBackendAndDatabaseConfigValidation(t *testing.T) {
	cfg := DefaultControllerConfig()
	cfg.StoreBackend = "invalid"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected unsupported store backend to be rejected")
	}

	cfg = DefaultControllerConfig()
	cfg.StoreBackend = StoreBackendPostgres
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected postgres backend without URL to be rejected")
	}

	secret := "super-secret-pass-9876"
	for _, badURL := range []string{
		"://bad-url",
		"mysql://user:" + secret + "@127.0.0.1:5432/nexusgrid",
		"postgres://user:" + secret + "@:5432/nexusgrid",
		"postgres://user:" + secret + "@127.0.0.1:5432/",
	} {
		cfg = DefaultControllerConfig()
		cfg.StoreBackend = StoreBackendPostgres
		cfg.Database.URL = badURL
		err := cfg.Validate()
		if err == nil {
			t.Fatalf("expected bad URL %q to be rejected", SanitizeDatabaseURL(badURL))
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("validation error leaked secret: %v", err)
		}
	}

	cfg = DefaultControllerConfig()
	cfg.StoreBackend = StoreBackendPostgres
	cfg.Database.URL = "postgres://nexusgrid_app:" + secret + "@127.0.0.1:5432/nexusgrid?sslmode=disable"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid postgres config, got: %v", err)
	}
	sanitized := SanitizeDatabaseURL(cfg.Database.URL)
	if strings.Contains(sanitized, secret) || !strings.Contains(sanitized, "REDACTED") {
		t.Fatalf("SanitizeDatabaseURL did not redact password: %q", sanitized)
	}
}

func TestProductionProfileValidation(t *testing.T) {
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.crt")
	cert := filepath.Join(dir, "ctrl.crt")
	key := filepath.Join(dir, "ctrl.key")
	for _, p := range []string{ca, cert, key} {
		if err := os.WriteFile(p, []byte("placeholder"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	validProd := func() ControllerConfig {
		cfg := DefaultControllerConfig()
		cfg.Profile = ProfileProduction
		cfg.ListenAddr = "0.0.0.0:9090"
		cfg.StoreBackend = StoreBackendPostgres
		cfg.Database.URL = "postgres://nexusgrid_app:pass@127.0.0.1:5432/nexusgrid?sslmode=disable"
		cfg.SecurityMode = security.SecurityModeMTLS
		cfg.TLS = security.TLSConfig{CAFile: ca, CertFile: cert, KeyFile: key}
		return cfg
	}

	if err := validProd().Validate(); err != nil {
		t.Fatalf("expected valid production config, got: %v", err)
	}

	// Reject memory store in production.
	cfg := validProd()
	cfg.StoreBackend = StoreBackendMemory
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected production profile with memory store to be rejected")
	}

	// Reject loopback security mode in production.
	cfg = validProd()
	cfg.SecurityMode = security.SecurityModeLoopback
	cfg.ListenAddr = "127.0.0.1:9090"
	cfg.TLS = security.TLSConfig{}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected production profile with loopback security mode to be rejected")
	}

	// Reject implicit (empty) security mode in production.
	cfg = validProd()
	cfg.SecurityMode = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected production profile with empty security mode to be rejected")
	}

	// Reject unknown profile.
	cfg = DefaultControllerConfig()
	cfg.Profile = "staging-unknown"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected unknown profile to be rejected")
	}
}

func TestControllerLimitsAndTimeoutsValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ControllerConfig)
	}{
		{"zero session timeout", func(c *ControllerConfig) { c.SessionTimeout = 0 }},
		{"zero call timeout", func(c *ControllerConfig) { c.CallTimeout = 0 }},
		{"zero shutdown timeout", func(c *ControllerConfig) { c.ShutdownTimeout = 0 }},
		{"zero max message size", func(c *ControllerConfig) { c.MaxMessageSize = 0 }},
		{"zero max concurrent streams", func(c *ControllerConfig) { c.MaxConcurrentStreams = 0 }},
		{"zero max concurrent requests", func(c *ControllerConfig) { c.MaxConcurrentRequests = 0 }},
		{"zero max jobs", func(c *ControllerConfig) { c.MaxJobs = 0 }},
		{"zero max total tasks", func(c *ControllerConfig) { c.MaxTotalTasks = 0 }},
		{"zero max workers", func(c *ControllerConfig) { c.MaxWorkers = 0 }},
		{"zero max slots per worker", func(c *ControllerConfig) { c.MaxSlotsPerWorker = 0 }},
		{"negative db conn lifetime", func(c *ControllerConfig) {
			c.StoreBackend = StoreBackendPostgres
			c.Database.URL = "postgres://u:p@127.0.0.1:5432/db"
			c.Database.MaxConnLifetime = -1 * time.Second
		}},
		{"negative db conn idle time", func(c *ControllerConfig) {
			c.StoreBackend = StoreBackendPostgres
			c.Database.URL = "postgres://u:p@127.0.0.1:5432/db"
			c.Database.MaxConnIdleTime = -1 * time.Second
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultControllerConfig()
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}
