package controller

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

const maxWorkerIDLen = 128

// ErrInvalidWorkerRegistration is returned when worker registration parameters or capabilities are invalid.
var ErrInvalidWorkerRegistration = errors.New("invalid worker registration")

// WorkerRegistry manages worker registrations, capability validation, and session liveness.
type WorkerRegistry struct {
	store          store.DistributedStore
	workloads      *workloads.Registry
	sessionTimeout time.Duration
}

// NewWorkerRegistry constructs a WorkerRegistry backed by the given store and workload registry.
func NewWorkerRegistry(st store.DistributedStore, reg *workloads.Registry, sessionTimeout time.Duration) (*WorkerRegistry, error) {
	if st == nil {
		return nil, fmt.Errorf("%w: store must not be nil", ErrInvalidEngineConfig)
	}
	if reg == nil {
		return nil, fmt.Errorf("%w: workload registry must not be nil", ErrInvalidEngineConfig)
	}
	if sessionTimeout < 0 {
		return nil, fmt.Errorf("%w: session timeout must not be negative", ErrInvalidEngineConfig)
	}
	return &WorkerRegistry{
		store:          st,
		workloads:      reg,
		sessionTimeout: sessionTimeout,
	}, nil
}

// Register validates worker identity, slot count, and workload capabilities, then creates/replaces or deduplicates the session.
func (r *WorkerRegistry) Register(workerID domain.WorkerID, registrationID domain.RegistrationID, supported []domain.WorkloadID, slots int32) (*domain.WorkerSession, bool, error) {
	return r.RegisterForPrincipal("", workerID, registrationID, supported, slots)
}

// RegisterForPrincipal validates worker identity and registers a session bound to principalID.
func (r *WorkerRegistry) RegisterForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, registrationID domain.RegistrationID, supported []domain.WorkloadID, slots int32) (*domain.WorkerSession, bool, error) {
	if err := validateWorkerID(workerID); err != nil {
		return nil, false, err
	}
	if slots <= 0 {
		return nil, false, fmt.Errorf("%w: available_slots (%d) must be > 0", ErrInvalidWorkerRegistration, slots)
	}
	if len(supported) == 0 {
		return nil, false, fmt.Errorf("%w: supported_workloads must not be empty", ErrInvalidWorkerRegistration)
	}
	for _, wid := range supported {
		if _, err := r.workloads.Lookup(wid); err != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrInvalidWorkerRegistration, err)
		}
	}

	return r.store.RegisterWorker(store.RegisterWorkerParams{
		PrincipalID:        principalID,
		WorkerID:           workerID,
		RegistrationID:     registrationID,
		SupportedWorkloads: supported,
		TotalSlots:         slots,
	})
}

// Heartbeat validates session liveness and updates the last heartbeat timestamp without renewing leases.
func (r *WorkerRegistry) Heartbeat(workerID domain.WorkerID, sessionID domain.SessionID, availableSlots int32) (time.Time, error) {
	return r.HeartbeatForPrincipal("", workerID, sessionID, availableSlots)
}

// HeartbeatForPrincipal validates session liveness for principalID and updates the last heartbeat timestamp.
func (r *WorkerRegistry) HeartbeatForPrincipal(principalID domain.PrincipalID, workerID domain.WorkerID, sessionID domain.SessionID, availableSlots int32) (time.Time, error) {
	if err := validateWorkerID(workerID); err != nil {
		return time.Time{}, err
	}
	if strings.TrimSpace(string(sessionID)) == "" {
		return time.Time{}, fmt.Errorf("%w: session_id must not be empty", ErrInvalidWorkerRegistration)
	}
	if availableSlots < 0 {
		return time.Time{}, fmt.Errorf("%w: available_slots (%d) must be >= 0", ErrInvalidWorkerRegistration, availableSlots)
	}
	return r.store.HeartbeatForPrincipal(principalID, workerID, sessionID, r.sessionTimeout)
}

// GetSession returns a defensive copy of the worker's registered session.
func (r *WorkerRegistry) GetSession(workerID domain.WorkerID) (*domain.WorkerSession, error) {
	return r.store.GetWorkerSession(workerID)
}

func validateWorkerID(id domain.WorkerID) error {
	s := string(id)
	if strings.TrimSpace(s) == "" || s != strings.TrimSpace(s) {
		return fmt.Errorf("%w: worker_id must not be empty or have surrounding whitespace", ErrInvalidWorkerRegistration)
	}
	if len(s) > maxWorkerIDLen {
		return fmt.Errorf("%w: worker_id exceeds maximum length (%d)", ErrInvalidWorkerRegistration, maxWorkerIDLen)
	}
	return nil
}
