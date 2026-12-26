package controller

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

// ErrInvalidClaimRequest is returned when a ClaimTask request is malformed or declares unsupported capabilities.
var ErrInvalidClaimRequest = errors.New("invalid claim request")

// ClaimRequest represents a validated pull-based scheduling request from a worker slot.
type ClaimRequest struct {
	PrincipalID        domain.PrincipalID
	WorkerID           domain.WorkerID
	SessionID          domain.SessionID
	SlotID             domain.SlotID
	ClaimID            domain.ClaimID
	SupportedWorkloads []domain.WorkloadID
}

// Scheduler performs deterministic, pull-based task assignment backed by an atomic DistributedStore.
type Scheduler struct {
	store            store.DistributedStore
	workloads        *workloads.Registry
	lease            config.LeaseConfig
	sessionTimeout   time.Duration
	noWorkRetryDelay time.Duration
}

// NewScheduler constructs a Scheduler with the given store, workload registry, and timing config.
func NewScheduler(
	st store.DistributedStore,
	reg *workloads.Registry,
	lease config.LeaseConfig,
	sessionTimeout time.Duration,
	noWorkRetryDelay time.Duration,
) (*Scheduler, error) {
	if st == nil {
		return nil, fmt.Errorf("%w: store must not be nil", ErrInvalidEngineConfig)
	}
	if reg == nil {
		return nil, fmt.Errorf("%w: workload registry must not be nil", ErrInvalidEngineConfig)
	}
	if err := lease.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidEngineConfig, err)
	}
	if noWorkRetryDelay <= 0 {
		return nil, fmt.Errorf("%w: no_work_retry_delay must be positive", ErrInvalidEngineConfig)
	}
	return &Scheduler{
		store:            st,
		workloads:        reg,
		lease:            lease,
		sessionTimeout:   sessionTimeout,
		noWorkRetryDelay: noWorkRetryDelay,
	}, nil
}

// Claim atomically claims the oldest ready compatible pending task for the requesting worker slot,
// or returns a NoWork outcome if no compatible pending task is available.
func (s *Scheduler) Claim(req ClaimRequest) (*store.ClaimTaskOutcome, error) {
	if err := validateWorkerID(req.WorkerID); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidClaimRequest, err)
	}
	if strings.TrimSpace(string(req.SessionID)) == "" {
		return nil, fmt.Errorf("%w: session_id must not be empty", ErrInvalidClaimRequest)
	}
	if strings.TrimSpace(string(req.SlotID)) == "" {
		return nil, fmt.Errorf("%w: slot_id must not be empty", ErrInvalidClaimRequest)
	}
	if strings.TrimSpace(string(req.ClaimID)) == "" {
		return nil, fmt.Errorf("%w: claim_id must not be empty", ErrInvalidClaimRequest)
	}
	if len(req.SupportedWorkloads) == 0 {
		return nil, fmt.Errorf("%w: supported_workloads must not be empty", ErrInvalidClaimRequest)
	}
	for _, wid := range req.SupportedWorkloads {
		if _, err := s.workloads.Lookup(wid); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidClaimRequest, err)
		}
	}

	return s.store.ClaimTask(store.ClaimTaskParams{
		PrincipalID:        req.PrincipalID,
		WorkerID:           req.WorkerID,
		SessionID:          req.SessionID,
		SlotID:             req.SlotID,
		ClaimID:            req.ClaimID,
		SupportedWorkloads: req.SupportedWorkloads,
		LeaseDuration:      s.lease.LeaseDuration,
		AttemptDeadline:    s.lease.AttemptDeadline,
		SessionTimeout:     s.sessionTimeout,
	})
}

// NoWorkRetryDelay returns the bounded polling delay for NoWork responses.
func (s *Scheduler) NoWorkRetryDelay() time.Duration {
	return s.noWorkRetryDelay
}
