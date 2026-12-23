package domain

import "testing"

func TestJobStateTerminal(t *testing.T) {
	if JobStateUnspecified.IsTerminal() || JobStatePending.IsTerminal() || JobStateRunning.IsTerminal() {
		t.Fatal("non-terminal job state reported as terminal")
	}
	if !JobStateCompleted.IsTerminal() || !JobStateFailed.IsTerminal() || !JobStateCancelled.IsTerminal() {
		t.Fatal("terminal job state reported as non-terminal")
	}
}

func TestTaskStateTerminal(t *testing.T) {
	if TaskStateUnspecified.IsTerminal() || TaskStatePending.IsTerminal() || TaskStateLeased.IsTerminal() {
		t.Fatal("non-terminal task state reported as terminal")
	}
	if !TaskStateCompleted.IsTerminal() || !TaskStateFailed.IsTerminal() || !TaskStateCancelled.IsTerminal() {
		t.Fatal("terminal task state reported as non-terminal")
	}
}

func TestAttemptStateTerminal(t *testing.T) {
	if AttemptStateUnspecified.IsTerminal() || AttemptStateActive.IsTerminal() {
		t.Fatal("non-terminal attempt state reported as terminal")
	}
	for _, s := range []AttemptState{
		AttemptStateCompleted,
		AttemptStateFailed,
		AttemptStateExpired,
		AttemptStateRevoked,
	} {
		if !s.IsTerminal() {
			t.Fatalf("attempt state %q should be terminal", s)
		}
	}
}

func TestJobStateString(t *testing.T) {
	cases := []struct {
		name  string
		state JobState
		want  string
	}{
		{name: "zero unspecified", state: JobStateUnspecified, want: "unspecified"},
		{name: "pending", state: JobStatePending, want: "pending"},
		{name: "running", state: JobStateRunning, want: "running"},
		{name: "completed", state: JobStateCompleted, want: "completed"},
		{name: "failed", state: JobStateFailed, want: "failed"},
		{name: "cancelled", state: JobStateCancelled, want: "cancelled"},
		{name: "unrecognized positive", state: JobState(99), want: "unknown"},
		{name: "unrecognized negative", state: JobState(-1), want: "unknown"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.state.String(); got != tc.want {
				t.Fatalf("JobState(%d).String() = %q, want %q", tc.state, got, tc.want)
			}
		})
	}
}

func TestTaskStateString(t *testing.T) {
	cases := []struct {
		name  string
		state TaskState
		want  string
	}{
		{name: "zero unspecified", state: TaskStateUnspecified, want: "unspecified"},
		{name: "pending", state: TaskStatePending, want: "pending"},
		{name: "leased", state: TaskStateLeased, want: "leased"},
		{name: "completed", state: TaskStateCompleted, want: "completed"},
		{name: "failed", state: TaskStateFailed, want: "failed"},
		{name: "cancelled", state: TaskStateCancelled, want: "cancelled"},
		{name: "unrecognized positive", state: TaskState(99), want: "unknown"},
		{name: "unrecognized negative", state: TaskState(-1), want: "unknown"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.state.String(); got != tc.want {
				t.Fatalf("TaskState(%d).String() = %q, want %q", tc.state, got, tc.want)
			}
		})
	}
}

func TestAttemptStateString(t *testing.T) {
	cases := []struct {
		name  string
		state AttemptState
		want  string
	}{
		{name: "zero unspecified", state: AttemptStateUnspecified, want: "unspecified"},
		{name: "active", state: AttemptStateActive, want: "active"},
		{name: "completed", state: AttemptStateCompleted, want: "completed"},
		{name: "failed", state: AttemptStateFailed, want: "failed"},
		{name: "expired", state: AttemptStateExpired, want: "expired"},
		{name: "revoked", state: AttemptStateRevoked, want: "revoked"},
		{name: "unrecognized positive", state: AttemptState(99), want: "unknown"},
		{name: "unrecognized negative", state: AttemptState(-1), want: "unknown"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.state.String(); got != tc.want {
				t.Fatalf("AttemptState(%d).String() = %q, want %q", tc.state, got, tc.want)
			}
		})
	}
}
