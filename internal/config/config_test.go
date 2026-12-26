package config

import (
	"strings"
	"testing"
	"time"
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
