package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"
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

// ControllerConfig holds the controller configuration boundaries.
type ControllerConfig struct {
	ListenAddr        string
	HeartbeatInterval time.Duration
	NoWorkRetryDelay  time.Duration
	SessionTimeout    time.Duration
	CallTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxMessageSize    int
	MaxJobs           int
	MaxTotalTasks     int
	MaxWorkers        int
	MaxSlotsPerWorker int
	Lease             LeaseConfig
	Retry             RetryPolicy
}

// DefaultControllerConfig returns a valid loopback-only controller configuration.
func DefaultControllerConfig() ControllerConfig {
	return ControllerConfig{
		ListenAddr:        DefaultListenAddr,
		HeartbeatInterval: DefaultHeartbeatInterval,
		NoWorkRetryDelay:  DefaultNoWorkRetryDelay,
		SessionTimeout:    DefaultSessionTimeout,
		CallTimeout:       DefaultCallTimeout,
		ShutdownTimeout:   DefaultShutdownTimeout,
		MaxMessageSize:    DefaultMaxMessageSize,
		MaxJobs:           DefaultMaxJobs,
		MaxTotalTasks:     DefaultMaxTotalTasks,
		MaxWorkers:        DefaultMaxWorkers,
		MaxSlotsPerWorker: DefaultMaxSlotsPerWorker,
		Lease:             DefaultLeaseConfig(),
		Retry:             DefaultRetryPolicy(),
	}
}

// Validate checks networking boundaries, intervals, lease configuration, and retry policy.
func (c ControllerConfig) Validate() error {
	if err := ValidateLoopbackAddr(c.ListenAddr); err != nil {
		return err
	}
	if c.HeartbeatInterval <= 0 {
		return errors.New("heartbeat interval must be positive")
	}
	if c.NoWorkRetryDelay <= 0 {
		return errors.New("no-work retry delay must be positive")
	}
	if err := c.Lease.Validate(); err != nil {
		return fmt.Errorf("invalid lease config: %w", err)
	}
	if err := c.Retry.Validate(); err != nil {
		return fmt.Errorf("invalid retry policy: %w", err)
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
