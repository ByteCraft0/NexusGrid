package domain

import "testing"

func TestClassifyFailurePolicy(t *testing.T) {
	cases := []struct {
		name      string
		failure   *Failure
		wantCode  FailureCode
		wantRetry bool
	}{
		{
			name:      "nil failure",
			failure:   nil,
			wantCode:  FailureCodeUnspecified,
			wantRetry: false,
		},
		{
			name:      "lease expired always retryable",
			failure:   &Failure{Code: FailureCodeLeaseExpired, Message: "expired", Retryable: false},
			wantCode:  FailureCodeLeaseExpired,
			wantRetry: true,
		},
		{
			name:      "worker lost always retryable",
			failure:   &Failure{Code: FailureCodeWorkerLost, Message: "lost", Retryable: false},
			wantCode:  FailureCodeWorkerLost,
			wantRetry: true,
		},
		{
			name:      "deadline exceeded bounded retryable",
			failure:   &Failure{Code: FailureCodeDeadlineExceeded, Message: "deadline", Retryable: false},
			wantCode:  FailureCodeDeadlineExceeded,
			wantRetry: true,
		},
		{
			name:      "transient execution error retryable",
			failure:   &Failure{Code: FailureCodeExecutionError, Message: "temp", Retryable: true},
			wantCode:  FailureCodeExecutionError,
			wantRetry: true,
		},
		{
			name:      "permanent execution error non-retryable",
			failure:   &Failure{Code: FailureCodeExecutionError, Message: "perm", Retryable: false},
			wantCode:  FailureCodeExecutionError,
			wantRetry: false,
		},
		{
			name:      "invalid input non-retryable even if worker requests retry",
			failure:   &Failure{Code: FailureCodeInvalidInput, Message: "bad", Retryable: true},
			wantCode:  FailureCodeInvalidInput,
			wantRetry: false,
		},
		{
			name:      "cancelled non-retryable even if worker requests retry",
			failure:   &Failure{Code: FailureCodeCancelled, Message: "cancel", Retryable: true},
			wantCode:  FailureCodeCancelled,
			wantRetry: false,
		},
		{
			name:      "internal non-retryable even if worker requests retry",
			failure:   &Failure{Code: FailureCodeInternal, Message: "bug", Retryable: true},
			wantCode:  FailureCodeInternal,
			wantRetry: false,
		},
		{
			name:      "unknown code non-retryable",
			failure:   &Failure{Code: FailureCode(999), Message: "unknown", Retryable: true},
			wantCode:  FailureCodeUnspecified,
			wantRetry: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyFailure(tc.failure)
			if got.Code != tc.wantCode || got.Retryable != tc.wantRetry {
				t.Fatalf("ClassifyFailure(%+v) = %+v, want code=%s retryable=%v", tc.failure, got, tc.wantCode, tc.wantRetry)
			}
		})
	}
}

func TestFailureEqual(t *testing.T) {
	a := &Failure{Code: FailureCodeExecutionError, Message: "err", Retryable: true}
	b := &Failure{Code: FailureCodeExecutionError, Message: "err", Retryable: true}
	c := &Failure{Code: FailureCodeExecutionError, Message: "other", Retryable: true}

	if !a.Equal(b) {
		t.Fatal("expected equal failures to return true")
	}
	if a.Equal(c) {
		t.Fatal("expected different failures to return false")
	}
	if (*Failure)(nil).Equal(a) || a.Equal(nil) {
		t.Fatal("expected nil comparison with non-nil to return false")
	}
	if !(*Failure)(nil).Equal(nil) {
		t.Fatal("expected nil.Equal(nil) to return true")
	}
}
