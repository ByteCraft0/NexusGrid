package store

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

// ListJobsForOwner returns a bounded, stably ordered page of jobs owned by filter.OwnerID.
func (s *MemoryStore) ListJobsForOwner(ctx context.Context, filter JobFilter) (*ListJobsResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if filter.OwnerID == "" {
		return nil, fmt.Errorf("%w: owner_id is required", ErrInvalidStoreInput)
	}
	offset, limit, err := NormalizePagination(filter.Offset, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination", err)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var counts JobStateCounts
	matched := make([]*domain.Job, 0)
	for _, j := range s.jobs {
		if j.OwnerID != filter.OwnerID {
			continue
		}
		counts.Total++
		switch j.State {
		case domain.JobStatePending:
			counts.Pending++
		case domain.JobStateRunning:
			counts.Running++
		case domain.JobStateCompleted:
			counts.Completed++
		case domain.JobStateFailed:
			counts.Failed++
		case domain.JobStateCancelled:
			counts.Cancelled++
		}
		if filter.State != domain.JobStateUnspecified && j.State != filter.State {
			continue
		}
		if !MatchesSearch(filter.Search, string(j.ID), string(j.RequestID), string(j.Workload)) {
			continue
		}
		matched = append(matched, j)
	}

	// Order newest first, with deterministic job_id tie-breaker.
	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].CreatedAt.After(matched[j].CreatedAt)
		}
		return matched[i].ID > matched[j].ID
	})

	total := len(matched)
	if offset >= total {
		return &ListJobsResult{
			Jobs:       nil,
			TotalCount: total,
			NextOffset: total,
			HasMore:    false,
			Counts:     counts,
		}, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := make([]*domain.Job, 0, end-offset)
	for _, j := range matched[offset:end] {
		page = append(page, j.Clone())
	}

	return &ListJobsResult{
		Jobs:       page,
		TotalCount: total,
		NextOffset: end,
		HasMore:    end < total,
		Counts:     counts,
	}, nil
}

// ListWorkers returns a bounded, stably ordered page of worker sessions for authorized observers.
func (s *MemoryStore) ListWorkers(ctx context.Context, filter WorkerFilter) (*ListWorkersResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	offset, limit, err := NormalizePagination(filter.Offset, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination", err)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now().UTC()
	matched := make([]WorkerView, 0, len(s.workers))
	for key, sess := range s.workers {
		actState := DeriveWorkerActivityState(sess, now, filter.SessionTimeout)
		if filter.Status != domain.SessionStatusUnspecified && sess.Status != filter.Status {
			continue
		}
		if filter.ActivityState != "" && actState != filter.ActivityState {
			continue
		}
		if !MatchesSearch(filter.Search, string(sess.WorkerID), string(sess.PrincipalID), string(sess.SessionID)) {
			continue
		}
		activeJobs := s.activeJobIDsForSessionLocked(key, sess.SessionID)
		matched = append(matched, WorkerView{
			Session:       sess.Clone(),
			ActivityState: actState,
			ActiveJobIDs:  activeJobs,
		})
	}

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Session.WorkerID != matched[j].Session.WorkerID {
			return matched[i].Session.WorkerID < matched[j].Session.WorkerID
		}
		return matched[i].Session.PrincipalID < matched[j].Session.PrincipalID
	})

	total := len(matched)
	if offset >= total {
		return &ListWorkersResult{
			Workers:    nil,
			TotalCount: total,
			NextOffset: total,
			HasMore:    false,
		}, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return &ListWorkersResult{
		Workers:    matched[offset:end],
		TotalCount: total,
		NextOffset: end,
		HasMore:    end < total,
	}, nil
}

// GetWorkerDetails returns a single worker session and its active slot summaries (no private workload payloads).
func (s *MemoryStore) GetWorkerDetails(ctx context.Context, principalID domain.PrincipalID, workerID domain.WorkerID, sessionTimeout time.Duration) (*WorkerView, []WorkerSlotView, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if workerID == "" {
		return nil, nil, fmt.Errorf("%w: worker_id is required", ErrInvalidStoreInput)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var found *domain.WorkerSession
	var foundKey workerKey
	if principalID != "" {
		key := workerKey{principalID: principalID, workerID: workerID}
		if sess, ok := s.workers[key]; ok {
			found = sess
			foundKey = key
		}
	} else {
		for key, sess := range s.workers {
			if sess.WorkerID == workerID {
				found = sess
				foundKey = key
				break
			}
		}
	}
	if found == nil {
		return nil, nil, fmt.Errorf("%w: %q", ErrWorkerNotFound, workerID)
	}

	now := time.Now().UTC()
	actState := DeriveWorkerActivityState(found, now, sessionTimeout)
	activeJobs := s.activeJobIDsForSessionLocked(foundKey, found.SessionID)
	slots := make([]WorkerSlotView, 0)
	for sk, attID := range s.slotAttempts {
		if sk.sessionID != found.SessionID {
			continue
		}
		sv := WorkerSlotView{
			SlotID:    sk.slotID,
			AttemptID: attID,
		}
		if att := s.attempts[attID]; att != nil {
			sv.TaskID = att.TaskID
			sv.JobID = att.JobID
			exp := att.LeaseExpiresAt
			sv.LeaseExpiresAt = &exp
		}
		slots = append(slots, sv)
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].SlotID < slots[j].SlotID })

	return &WorkerView{
		Session:       found.Clone(),
		ActivityState: actState,
		ActiveJobIDs:  activeJobs,
	}, slots, nil
}

func (s *MemoryStore) activeJobIDsForSessionLocked(_ workerKey, sessionID domain.SessionID) []domain.JobID {
	if sessionID == "" {
		return nil
	}
	seen := make(map[domain.JobID]struct{})
	for _, att := range s.attempts {
		if att.SessionID == sessionID && att.State == domain.AttemptStateActive {
			seen[att.JobID] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]domain.JobID, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// GetClusterSummary returns authorized worker/slot capacity and store metadata.
func (s *MemoryStore) GetClusterSummary(ctx context.Context, sessionTimeout time.Duration) (*ClusterSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now().UTC()
	sum := &ClusterSummary{
		StoreBackend:   "memory",
		SchemaVersion:  0,
		AuthorityEpoch: 0,
	}
	for _, sess := range s.workers {
		sum.TotalWorkers++
		act := DeriveWorkerActivityState(sess, now, sessionTimeout)
		switch act {
		case "busy":
			sum.ActiveWorkers++
			sum.BusyWorkers++
			sum.TotalSlots += sess.TotalSlots
			sum.OccupiedSlots += sess.OccupiedSlots
		case "idle":
			sum.ActiveWorkers++
			sum.IdleWorkers++
			sum.TotalSlots += sess.TotalSlots
			sum.OccupiedSlots += sess.OccupiedSlots
		case "expired":
			sum.ExpiredWorkers++
		case "unavailable":
			sum.UnavailableWorkers++
		}
	}
	sum.AvailableSlots = sum.TotalSlots - sum.OccupiedSlots
	if sum.AvailableSlots < 0 {
		sum.AvailableSlots = 0
	}
	return sum, nil
}

// ListActivity returns bounded chronological operational activity derived from MemoryStore state.
func (s *MemoryStore) ListActivity(ctx context.Context, filter ActivityFilter) (*ListActivityResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filter.ClusterWide && filter.OwnerID == "" {
		return nil, fmt.Errorf("%w: owner_id is required for client activity", ErrInvalidStoreInput)
	}
	offset, limit, err := NormalizePagination(filter.Offset, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination", err)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	records := make([]ActivityRecord, 0)

	// Job lifecycle events (owner-scoped for clients; anonymized for cluster-wide observer).
	for _, j := range s.jobs {
		if !filter.ClusterWide && j.OwnerID != filter.OwnerID {
			continue
		}
		detail := fmt.Sprintf("workload: %s, tasks: %d/%d", j.Workload, j.Progress.CompletedTasks, j.Progress.TotalTasks)
		if filter.ClusterWide {
			detail = fmt.Sprintf("tasks: %d/%d", j.Progress.CompletedTasks, j.Progress.TotalTasks)
		}
		records = append(records, ActivityRecord{
			EventID:   fmt.Sprintf("job-sub-%s", j.ID),
			EventType: "job_submitted",
			Severity:  "info",
			Source:    "authoritative",
			Timestamp: j.CreatedAt,
			JobID:     j.ID,
			Summary:   fmt.Sprintf("Job %s submitted", j.ID),
			Detail:    detail,
		})
		if j.CompletedAt != nil {
			evType := "job_completed"
			sev := "info"
			sum := fmt.Sprintf("Job %s completed (%d/%d tasks)", j.ID, j.Progress.CompletedTasks, j.Progress.TotalTasks)
			if j.State == domain.JobStateFailed {
				evType = "job_failed"
				sev = "error"
				sum = fmt.Sprintf("Job %s failed", j.ID)
			} else if j.State == domain.JobStateCancelled {
				evType = "job_cancelled"
				sev = "warning"
				sum = fmt.Sprintf("Job %s cancelled", j.ID)
			}
			records = append(records, ActivityRecord{
				EventID:   fmt.Sprintf("job-term-%s", j.ID),
				EventType: evType,
				Severity:  sev,
				Source:    "authoritative",
				Timestamp: *j.CompletedAt,
				JobID:     j.ID,
				Summary:   sum,
				Detail:    detail,
			})
		}
	}

	// Attempt events.
	for _, att := range s.attempts {
		if !filter.ClusterWide {
			j := s.jobs[att.JobID]
			if j == nil || j.OwnerID != filter.OwnerID {
				continue
			}
		}
		records = append(records, ActivityRecord{
			EventID:   fmt.Sprintf("att-start-%s", att.ID),
			EventType: "attempt_leased",
			Severity:  "info",
			Source:    "authoritative",
			Timestamp: att.CreatedAt,
			JobID:     att.JobID,
			TaskID:    att.TaskID,
			AttemptID: att.ID,
			WorkerID:  att.WorkerID,
			SessionID: att.SessionID,
			Summary:   fmt.Sprintf("Task %s attempt #%d leased to %s", att.TaskID, att.AttemptNumber, att.WorkerID),
			Detail:    fmt.Sprintf("slot: %s", att.SlotID),
		})
		if att.CompletedAt != nil && att.State != domain.AttemptStateActive {
			evType := "attempt_" + att.State.String()
			sev := "info"
			if att.State == domain.AttemptStateFailed {
				sev = "error"
			} else if att.State == domain.AttemptStateExpired || att.State == domain.AttemptStateRevoked {
				sev = "warning"
			}
			detail := fmt.Sprintf("state: %s", att.State.String())
			if att.Failure != nil && att.Failure.Message != "" && !filter.ClusterWide {
				detail = att.Failure.Message
			}
			records = append(records, ActivityRecord{
				EventID:   fmt.Sprintf("att-end-%s", att.ID),
				EventType: evType,
				Severity:  sev,
				Source:    "authoritative",
				Timestamp: *att.CompletedAt,
				JobID:     att.JobID,
				TaskID:    att.TaskID,
				AttemptID: att.ID,
				WorkerID:  att.WorkerID,
				SessionID: att.SessionID,
				Summary:   fmt.Sprintf("Task %s attempt #%d %s on %s", att.TaskID, att.AttemptNumber, att.State.String(), att.WorkerID),
				Detail:    detail,
			})
		}
	}

	// Worker session events (cluster-wide observer only).
	if filter.ClusterWide {
		for _, sess := range s.workers {
			records = append(records, ActivityRecord{
				EventID:   fmt.Sprintf("wrk-reg-%s", sess.SessionID),
				EventType: "worker_registered",
				Severity:  "info",
				Source:    "authoritative",
				Timestamp: sess.RegisteredAt,
				WorkerID:  sess.WorkerID,
				SessionID: sess.SessionID,
				Summary:   fmt.Sprintf("Worker %s registered (%d slots)", sess.WorkerID, sess.TotalSlots),
				Detail:    fmt.Sprintf("principal: %s", sess.PrincipalID),
			})
			if sess.Status == domain.SessionStatusInactive {
				records = append(records, ActivityRecord{
					EventID:   fmt.Sprintf("wrk-exp-%s", sess.SessionID),
					EventType: "session_expired",
					Severity:  "warning",
					Source:    "derived",
					Timestamp: sess.LastHeartbeatAt,
					WorkerID:  sess.WorkerID,
					SessionID: sess.SessionID,
					Summary:   fmt.Sprintf("Worker %s session %s inactive", sess.WorkerID, sess.SessionID),
					Detail:    fmt.Sprintf("last heartbeat: %s", sess.LastHeartbeatAt.UTC().Format(time.RFC3339)),
				})
			}
		}
	}

	filtered := make([]ActivityRecord, 0, len(records))
	for _, r := range records {
		if filter.Since != nil && r.Timestamp.Before(*filter.Since) {
			continue
		}
		if filter.Severity != "" && r.Severity != filter.Severity {
			continue
		}
		if filter.EventType != "" && r.EventType != filter.EventType {
			continue
		}
		if !MatchesSearch(filter.Search, string(r.JobID), string(r.TaskID), string(r.AttemptID), string(r.WorkerID), r.Summary) {
			continue
		}
		filtered = append(filtered, r)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if !filtered[i].Timestamp.Equal(filtered[j].Timestamp) {
			return filtered[i].Timestamp.After(filtered[j].Timestamp)
		}
		return filtered[i].EventID > filtered[j].EventID
	})

	total := len(filtered)
	if offset >= total {
		return &ListActivityResult{
			Events:     nil,
			TotalCount: total,
			NextOffset: total,
			HasMore:    false,
		}, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return &ListActivityResult{
		Events:     filtered[offset:end],
		TotalCount: total,
		NextOffset: end,
		HasMore:    end < total,
	}, nil
}
