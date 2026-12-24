package workloads

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

var (
	// ErrDuplicateWorkload is returned when registering a workload ID that is already registered.
	ErrDuplicateWorkload = errors.New("duplicate workload registration")

	// ErrInvalidResult is returned when a task result fails type or semantic validation.
	ErrInvalidResult = errors.New("invalid task result")

	// ErrResourceLimitExceeded is returned when input bounds or task counts exceed configured limits.
	ErrResourceLimitExceeded = errors.New("workload resource limit exceeded")

	// ErrResultOverflow is returned when aggregating task results would overflow numerical bounds.
	ErrResultOverflow = errors.New("result aggregation overflow")
)

// PartitionedTask describes a single deterministic task produced by partitioning a job input.
type PartitionedTask struct {
	ID      domain.TaskID
	Ordinal int
	Input   domain.TaskInput
}

// WorkloadHandler defines the typed contract for an approved computational workload.
type WorkloadHandler interface {
	ID() domain.WorkloadID
	Version() string
	ValidateInput(input domain.WorkloadInput) error
	Partition(jobID domain.JobID, input domain.WorkloadInput) ([]PartitionedTask, error)
	Execute(ctx context.Context, input domain.TaskInput) (domain.TaskResult, error)
	ValidateResult(input domain.TaskInput, result domain.TaskResult) error
	Aggregate(results []domain.TaskResult) (domain.JobResult, error)
}

// Registry stores approved, strongly typed workload handlers keyed by WorkloadID.
type Registry struct {
	mu       sync.RWMutex
	handlers map[domain.WorkloadID]WorkloadHandler
}

// NewRegistry creates an empty workload registry.
func NewRegistry() *Registry {
	return &Registry{
		handlers: make(map[domain.WorkloadID]WorkloadHandler),
	}
}

// NewDefaultRegistry creates a registry pre-populated with all Phase 01 approved workloads.
func NewDefaultRegistry() (*Registry, error) {
	r := NewRegistry()
	if err := r.Register(NewCountPrimesWorkload(DefaultCountPrimesLimits())); err != nil {
		return nil, err
	}
	return r, nil
}

// Register adds a typed workload handler to the registry.
// Duplicate registrations and invalid metadata are rejected.
func (r *Registry) Register(handler WorkloadHandler) error {
	if handler == nil {
		return fmt.Errorf("%w: workload handler must not be nil", ErrInvalidWorkloadParams)
	}
	id := handler.ID()
	if id == "" {
		return fmt.Errorf("%w: workload ID must not be empty", ErrInvalidWorkloadParams)
	}
	if handler.Version() == "" {
		return fmt.Errorf("%w: workload version must not be empty", ErrInvalidWorkloadParams)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.handlers[id]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateWorkload, id)
	}
	r.handlers[id] = handler
	return nil
}

// Lookup returns the registered handler for the given workload ID, or ErrUnsupportedWorkload.
func (r *Registry) Lookup(id domain.WorkloadID) (WorkloadHandler, error) {
	r.mu.RLock()
	handler, ok := r.handlers[id]
	r.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("%w: %q (arbitrary commands, scripts, and executables are not permitted)", ErrUnsupportedWorkload, id)
	}
	return handler, nil
}

// List returns a sorted list of all registered workload IDs.
func (r *Registry) List() []domain.WorkloadID {
	r.mu.RLock()
	ids := make([]domain.WorkloadID, 0, len(r.handlers))
	for id := range r.handlers {
		ids = append(ids, id)
	}
	r.mu.RUnlock()

	sort.Slice(ids, func(i, j int) bool {
		return ids[i] < ids[j]
	})
	return ids
}
