package store

import (
	"context"
	"strings"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

const (
	// DefaultManagementPageSize is the default page size for bounded management list queries.
	DefaultManagementPageSize = 20

	// MaxManagementPageSize is the strict upper bound for management list queries.
	MaxManagementPageSize = 100
)

// JobFilter defines bounded, owner-scoped filtering and pagination for listing jobs.
type JobFilter struct {
	OwnerID domain.PrincipalID
	Search  string
	State   domain.JobState
	Offset  int
	Limit   int
}

// JobStateCounts summarizes owned job counts by authoritative state.
type JobStateCounts struct {
	Total     int32
	Pending   int32
	Running   int32
	Completed int32
	Failed    int32
	Cancelled int32
}

// ListJobsResult holds a bounded page of owned jobs and state summary counts.
type ListJobsResult struct {
	Jobs       []*domain.Job
	TotalCount int
	NextOffset int
	HasMore    bool
	Counts     JobStateCounts
}

// WorkerFilter defines bounded filtering and pagination for listing worker sessions.
type WorkerFilter struct {
	Search         string
	Status         domain.SessionStatus
	ActivityState  string // "", "busy", "idle", "expired", "unavailable"
	Offset         int
	Limit          int
	SessionTimeout time.Duration
}

// WorkerView combines a worker session with its derived activity state and active job IDs.
type WorkerView struct {
	Session       *domain.WorkerSession
	ActivityState string
	ActiveJobIDs  []domain.JobID
}

// ListWorkersResult holds a bounded page of worker views.
type ListWorkersResult struct {
	Workers    []WorkerView
	TotalCount int
	NextOffset int
	HasMore    bool
}

// WorkerSlotView represents an active slot assignment without exposing private workload inputs/results.
type WorkerSlotView struct {
	SlotID         domain.SlotID
	TaskID         domain.TaskID
	JobID          domain.JobID
	AttemptID      domain.AttemptID
	LeaseExpiresAt *time.Time
}

// ClusterSummary holds authorized read-only cluster capacity and storage metadata.
type ClusterSummary struct {
	TotalWorkers       int32
	ActiveWorkers      int32
	IdleWorkers        int32
	BusyWorkers        int32
	ExpiredWorkers     int32
	UnavailableWorkers int32
	TotalSlots         int32
	OccupiedSlots      int32
	AvailableSlots     int32
	StoreBackend       string
	SchemaVersion      int32
	AuthorityEpoch     int64
}

// ActivityFilter defines bounded filtering and pagination for chronological activity queries.
type ActivityFilter struct {
	OwnerID     domain.PrincipalID
	ClusterWide bool
	Search      string
	Severity    string // "", "info", "warning", "error"
	EventType   string
	Since       *time.Time
	Offset      int
	Limit       int
}

// ActivityRecord represents a chronological operational event derived from store state.
type ActivityRecord struct {
	EventID   string
	EventType string
	Severity  string // "info", "warning", "error"
	Source    string // "authoritative", "derived"
	Timestamp time.Time
	JobID     domain.JobID
	TaskID    domain.TaskID
	AttemptID domain.AttemptID
	WorkerID  domain.WorkerID
	SessionID domain.SessionID
	Summary   string
	Detail    string
}

// ListActivityResult holds a bounded page of chronological activity records.
type ListActivityResult struct {
	Events     []ActivityRecord
	TotalCount int
	NextOffset int
	HasMore    bool
}

// ManagementStore defines bounded, cancellation-aware read operations for Phase 06 management APIs.
type ManagementStore interface {
	ListJobsForOwner(ctx context.Context, filter JobFilter) (*ListJobsResult, error)
	ListWorkers(ctx context.Context, filter WorkerFilter) (*ListWorkersResult, error)
	GetWorkerDetails(ctx context.Context, principalID domain.PrincipalID, workerID domain.WorkerID, sessionTimeout time.Duration) (*WorkerView, []WorkerSlotView, error)
	GetClusterSummary(ctx context.Context, sessionTimeout time.Duration) (*ClusterSummary, error)
	ListActivity(ctx context.Context, filter ActivityFilter) (*ListActivityResult, error)
}

// NormalizePagination validates and bounds offset and limit for management queries.
func NormalizePagination(offset, limit int) (int, int, error) {
	if offset < 0 {
		return 0, 0, ErrInvalidStoreInput
	}
	if limit == 0 {
		limit = DefaultManagementPageSize
	}
	if limit < 0 || limit > MaxManagementPageSize {
		return 0, 0, ErrInvalidStoreInput
	}
	return offset, limit, nil
}

// DeriveWorkerActivityState computes "busy", "idle", "expired", or "unavailable" from session state.
func DeriveWorkerActivityState(sess *domain.WorkerSession, now time.Time, sessionTimeout time.Duration) string {
	if sess == nil {
		return "unavailable"
	}
	switch sess.Status {
	case domain.SessionStatusRevoked:
		return "unavailable"
	case domain.SessionStatusInactive:
		return "expired"
	case domain.SessionStatusActive:
		if sessionTimeout > 0 && !sess.LastHeartbeatAt.IsZero() && now.Sub(sess.LastHeartbeatAt) >= sessionTimeout {
			return "expired"
		}
		if sess.OccupiedSlots > 0 {
			return "busy"
		}
		return "idle"
	default:
		return "unavailable"
	}
}

// MatchesSearch reports whether any non-empty candidate contains the normalized query.
func MatchesSearch(query string, candidates ...string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, c := range candidates {
		if strings.Contains(strings.ToLower(c), q) {
			return true
		}
	}
	return false
}
