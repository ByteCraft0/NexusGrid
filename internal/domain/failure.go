package domain

// FailureClassification captures the controller's authoritative classification of a failure.
type FailureClassification struct {
	Code      FailureCode
	Retryable bool
	Reason    string
}

// ClassifyFailure applies the centralized controller failure-classification policy.
//
// Policy:
//   - Retryable (bounded by RetryPolicy.MaxAttempts):
//   - FailureCodeLeaseExpired: expired task lease.
//   - FailureCodeWorkerLost: worker session expiration or unexpected worker termination.
//   - FailureCodeDeadlineExceeded: hard attempt deadline exceeded (each retry gets a fresh deadline).
//   - FailureCodeExecutionError when explicitly marked Retryable=true (transient execution error).
//   - Non-retryable:
//   - FailureCodeInvalidInput: deterministic validation or parameter errors.
//   - FailureCodeCancelled: explicit job/task cancellation.
//   - FailureCodeExecutionError with Retryable=false (permanent execution error).
//   - FailureCodeInternal: internal/structural errors.
//   - FailureCodeUnspecified or unknown codes: rejected as non-retryable by default.
//
// Workers cannot force retries for non-retryable failure codes by setting Retryable=true.
func ClassifyFailure(f *Failure) FailureClassification {
	if f == nil {
		return FailureClassification{
			Code:      FailureCodeUnspecified,
			Retryable: false,
			Reason:    "nil failure is non-retryable",
		}
	}

	switch f.Code {
	case FailureCodeLeaseExpired:
		return FailureClassification{
			Code:      f.Code,
			Retryable: true,
			Reason:    "expired task lease is retryable",
		}
	case FailureCodeWorkerLost:
		return FailureClassification{
			Code:      f.Code,
			Retryable: true,
			Reason:    "worker loss or session expiration is retryable",
		}
	case FailureCodeDeadlineExceeded:
		return FailureClassification{
			Code:      f.Code,
			Retryable: true,
			Reason:    "hard attempt deadline expiration is bounded-retryable with fresh deadline",
		}
	case FailureCodeExecutionError:
		if f.Retryable {
			return FailureClassification{
				Code:      f.Code,
				Retryable: true,
				Reason:    "explicitly transient execution error is retryable",
			}
		}
		return FailureClassification{
			Code:      f.Code,
			Retryable: false,
			Reason:    "permanent execution error is non-retryable",
		}
	case FailureCodeInvalidInput:
		return FailureClassification{
			Code:      f.Code,
			Retryable: false,
			Reason:    "invalid input is non-retryable",
		}
	case FailureCodeCancelled:
		return FailureClassification{
			Code:      f.Code,
			Retryable: false,
			Reason:    "explicit cancellation is non-retryable",
		}
	case FailureCodeInternal:
		return FailureClassification{
			Code:      f.Code,
			Retryable: false,
			Reason:    "internal error is non-retryable",
		}
	default:
		return FailureClassification{
			Code:      FailureCodeUnspecified,
			Retryable: false,
			Reason:    "unknown failure code is non-retryable",
		}
	}
}

// Equal reports whether two Failure values represent the same failure code and message.
func (f *Failure) Equal(other *Failure) bool {
	if f == nil || other == nil {
		return f == other
	}
	return f.Code == other.Code && f.Message == other.Message && f.Retryable == other.Retryable
}
