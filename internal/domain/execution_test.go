package domain

import (
	"errors"
	"testing"
	"time"
)

type stubWorkloadInput struct{ id WorkloadID }

func (s stubWorkloadInput) WorkloadID() WorkloadID { return s.id }
func (s stubWorkloadInput) Clone() WorkloadInput   { return s }

type stubTaskInput struct{ id WorkloadID }

func (s stubTaskInput) WorkloadID() WorkloadID { return s.id }
func (s stubTaskInput) Clone() TaskInput       { return s }

type stubTaskResult struct{ id WorkloadID }

func (s stubTaskResult) WorkloadID() WorkloadID      { return s.id }
func (s stubTaskResult) Equal(other TaskResult) bool { return other == s }
func (s stubTaskResult) Clone() TaskResult           { return s }

type stubJobResult struct{ id WorkloadID }

func (s stubJobResult) WorkloadID() WorkloadID { return s.id }
func (s stubJobResult) Clone() JobResult       { return s }

func TestFailureCodeString(t *testing.T) {
	cases := []struct {
		code FailureCode
		want string
	}{
		{FailureCodeUnspecified, "unspecified"},
		{FailureCodeInvalidInput, "invalid_input"},
		{FailureCodeExecutionError, "execution_error"},
		{FailureCodeDeadlineExceeded, "deadline_exceeded"},
		{FailureCodeLeaseExpired, "lease_expired"},
		{FailureCodeCancelled, "cancelled"},
		{FailureCodeWorkerLost, "worker_lost"},
		{FailureCodeInternal, "internal"},
		{FailureCode(99), "unknown"},
	}
	for _, tc := range cases {
		if got := tc.code.String(); got != tc.want {
			t.Fatalf("FailureCode(%d).String() = %q, want %q", tc.code, got, tc.want)
		}
	}
}

func TestJobStateTransitions(t *testing.T) {
	valid := [][2]JobState{
		{JobStatePending, JobStateRunning},
		{JobStatePending, JobStateFailed},
		{JobStatePending, JobStateCancelled},
		{JobStateRunning, JobStateCompleted},
		{JobStateRunning, JobStateFailed},
		{JobStateRunning, JobStateCancelled},
	}
	for _, pair := range valid {
		if err := ValidateJobTransition(pair[0], pair[1]); err != nil {
			t.Fatalf("expected valid transition %s -> %s, got %v", pair[0], pair[1], err)
		}
	}

	invalid := [][2]JobState{
		{JobStateUnspecified, JobStatePending},
		{JobStatePending, JobStateCompleted},
		{JobStateRunning, JobStatePending},
		{JobStateCompleted, JobStateRunning},
		{JobStateCompleted, JobStateFailed},
		{JobStateFailed, JobStateRunning},
		{JobStateFailed, JobStateCompleted},
		{JobStateCancelled, JobStateRunning},
		{JobStateCancelled, JobStatePending},
	}
	for _, pair := range invalid {
		err := ValidateJobTransition(pair[0], pair[1])
		if !errors.Is(err, ErrInvalidStateTransition) {
			t.Fatalf("expected ErrInvalidStateTransition for %s -> %s, got %v", pair[0], pair[1], err)
		}
	}
}

func TestTaskStateTransitions(t *testing.T) {
	valid := [][2]TaskState{
		{TaskStatePending, TaskStateLeased},
		{TaskStatePending, TaskStateFailed},
		{TaskStatePending, TaskStateCancelled},
		{TaskStateLeased, TaskStatePending},
		{TaskStateLeased, TaskStateCompleted},
		{TaskStateLeased, TaskStateFailed},
		{TaskStateLeased, TaskStateCancelled},
	}
	for _, pair := range valid {
		if err := ValidateTaskTransition(pair[0], pair[1]); err != nil {
			t.Fatalf("expected valid transition %s -> %s, got %v", pair[0], pair[1], err)
		}
	}

	invalid := [][2]TaskState{
		{TaskStateUnspecified, TaskStatePending},
		{TaskStatePending, TaskStateCompleted},
		{TaskStateCompleted, TaskStateLeased},
		{TaskStateCompleted, TaskStateFailed},
		{TaskStateFailed, TaskStatePending},
		{TaskStateCancelled, TaskStateLeased},
	}
	for _, pair := range invalid {
		err := ValidateTaskTransition(pair[0], pair[1])
		if !errors.Is(err, ErrInvalidStateTransition) {
			t.Fatalf("expected ErrInvalidStateTransition for %s -> %s, got %v", pair[0], pair[1], err)
		}
	}
}

func TestAttemptStateTransitions(t *testing.T) {
	valid := [][2]AttemptState{
		{AttemptStateActive, AttemptStateCompleted},
		{AttemptStateActive, AttemptStateFailed},
		{AttemptStateActive, AttemptStateExpired},
		{AttemptStateActive, AttemptStateRevoked},
	}
	for _, pair := range valid {
		if err := ValidateAttemptTransition(pair[0], pair[1]); err != nil {
			t.Fatalf("expected valid transition %s -> %s, got %v", pair[0], pair[1], err)
		}
	}

	invalid := [][2]AttemptState{
		{AttemptStateUnspecified, AttemptStateActive},
		{AttemptStateCompleted, AttemptStateActive},
		{AttemptStateFailed, AttemptStateActive},
		{AttemptStateExpired, AttemptStateCompleted},
		{AttemptStateRevoked, AttemptStateFailed},
	}
	for _, pair := range invalid {
		err := ValidateAttemptTransition(pair[0], pair[1])
		if !errors.Is(err, ErrInvalidStateTransition) {
			t.Fatalf("expected ErrInvalidStateTransition for %s -> %s, got %v", pair[0], pair[1], err)
		}
	}
}

func TestCloneMethods(t *testing.T) {
	var nilFailure *Failure
	if nilFailure.Clone() != nil {
		t.Fatal("expected nil failure clone to be nil")
	}
	var nilJob *Job
	if nilJob.Clone() != nil {
		t.Fatal("expected nil job clone to be nil")
	}
	var nilTask *Task
	if nilTask.Clone() != nil {
		t.Fatal("expected nil task clone to be nil")
	}

	now := time.Now().UTC()
	job := &Job{
		ID:              "job-1",
		Workload:        "count_primes_v1",
		WorkloadVersion: "v1",
		Input:           stubWorkloadInput{id: "count_primes_v1"},
		State:           JobStateCompleted,
		TaskIDs:         []TaskID{"task-1"},
		Result:          stubJobResult{id: "count_primes_v1"},
		Failure:         &Failure{Code: FailureCodeInternal, Message: "err"},
		CreatedAt:       now,
		CompletedAt:     &now,
	}
	jobCopy := job.Clone()
	jobCopy.TaskIDs[0] = "mutated"
	jobCopy.Failure.Message = "mutated"
	if job.TaskIDs[0] != "task-1" || job.Failure.Message != "err" {
		t.Fatal("mutating cloned job affected original")
	}

	task := &Task{
		ID:          "task-1",
		JobID:       "job-1",
		Ordinal:     1,
		Workload:    "count_primes_v1",
		Input:       stubTaskInput{id: "count_primes_v1"},
		State:       TaskStateCompleted,
		Result:      stubTaskResult{id: "count_primes_v1"},
		Failure:     &Failure{Code: FailureCodeCancelled, Message: "cancelled"},
		CreatedAt:   now,
		CompletedAt: &now,
	}
	taskCopy := task.Clone()
	taskCopy.Failure.Message = "mutated"
	if task.Failure.Message != "cancelled" {
		t.Fatal("mutating cloned task affected original")
	}
}

func TestAttemptAndWorkerSessionClone(t *testing.T) {
	if ((*Attempt)(nil)).Clone() != nil {
		t.Fatal("expected nil Attempt clone to be nil")
	}
	if ((*WorkerSession)(nil)).Clone() != nil {
		t.Fatal("expected nil WorkerSession clone to be nil")
	}
	if ((*WorkerSession)(nil)).AvailableSlots() != 0 {
		t.Fatal("expected nil WorkerSession AvailableSlots to be 0")
	}

	now := time.Now().UTC()
	att := &Attempt{
		ID:          "att-1",
		JobID:       "job-1",
		TaskID:      "task-1",
		State:       AttemptStateFailed,
		CompletedAt: &now,
		Failure:     &Failure{Code: FailureCodeExecutionError, Message: "boom"},
	}
	attCopy := att.Clone()
	attCopy.Failure.Message = "mutated"
	*attCopy.CompletedAt = now.Add(time.Hour)
	if att.Failure.Message != "boom" || !att.CompletedAt.Equal(now) {
		t.Fatal("Attempt.Clone did not deep-copy Failure/CompletedAt")
	}

	sess := &WorkerSession{
		WorkerID:           "w1",
		SessionID:          "s1",
		SupportedWorkloads: []WorkloadID{"count_primes_v1"},
		TotalSlots:         4,
		OccupiedSlots:      1,
		Status:             SessionStatusActive,
	}
	if sess.AvailableSlots() != 3 {
		t.Fatalf("AvailableSlots = %d, want 3", sess.AvailableSlots())
	}
	sessCopy := sess.Clone()
	sessCopy.SupportedWorkloads[0] = "mutated"
	if sess.SupportedWorkloads[0] != "count_primes_v1" {
		t.Fatal("WorkerSession.Clone did not deep-copy SupportedWorkloads")
	}
	sess.OccupiedSlots = 5
	if sess.AvailableSlots() != 0 {
		t.Fatalf("AvailableSlots when over-occupied = %d, want 0", sess.AvailableSlots())
	}

	for _, st := range []SessionStatus{SessionStatusUnspecified, SessionStatusActive, SessionStatusInactive, SessionStatusRevoked, SessionStatus(99)} {
		if st.String() == "" {
			t.Fatalf("SessionStatus(%d).String() is empty", st)
		}
	}
}
