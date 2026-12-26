package postgres

import (
	"encoding/json"
	"fmt"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
)

type countPrimesJobInputJSON struct {
	RangeStart int64 `json:"range_start"`
	RangeEnd   int64 `json:"range_end"`
	ChunkSize  int64 `json:"chunk_size"`
}

type countPrimesTaskInputJSON struct {
	RangeStart int64 `json:"range_start"`
	RangeEnd   int64 `json:"range_end"`
}

type countPrimesResultJSON struct {
	PrimeCount int64 `json:"prime_count"`
}

func encodeWorkloadInput(input domain.WorkloadInput) ([]byte, error) {
	if input == nil {
		return nil, fmt.Errorf("%w: workload input must not be nil", store.ErrInvalidStoreInput)
	}
	switch v := input.(type) {
	case workloads.CountPrimesSpec:
		return json.Marshal(countPrimesJobInputJSON{
			RangeStart: v.RangeStart,
			RangeEnd:   v.RangeEnd,
			ChunkSize:  v.ChunkSize,
		})
	default:
		return nil, fmt.Errorf("%w: unsupported workload input %q", store.ErrInvalidStoreInput, input.WorkloadID())
	}
}

func decodeWorkloadInput(workload domain.WorkloadID, raw []byte) (domain.WorkloadInput, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	switch workload {
	case workloads.CountPrimesV1:
		var v countPrimesJobInputJSON
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("decode %s job input: %w", workload, err)
		}
		return workloads.CountPrimesSpec{
			RangeStart: v.RangeStart,
			RangeEnd:   v.RangeEnd,
			ChunkSize:  v.ChunkSize,
		}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported workload %q", store.ErrCorruptStoreState, workload)
	}
}

func encodeTaskInput(input domain.TaskInput) ([]byte, error) {
	if input == nil {
		return nil, fmt.Errorf("%w: task input must not be nil", store.ErrInvalidStoreInput)
	}
	switch v := input.(type) {
	case workloads.CountPrimesTaskInput:
		return json.Marshal(countPrimesTaskInputJSON{
			RangeStart: v.RangeStart,
			RangeEnd:   v.RangeEnd,
		})
	default:
		return nil, fmt.Errorf("%w: unsupported task input %q", store.ErrInvalidStoreInput, input.WorkloadID())
	}
}

func decodeTaskInput(workload domain.WorkloadID, raw []byte) (domain.TaskInput, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	switch workload {
	case workloads.CountPrimesV1:
		var v countPrimesTaskInputJSON
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("decode %s task input: %w", workload, err)
		}
		return workloads.CountPrimesTaskInput{
			RangeStart: v.RangeStart,
			RangeEnd:   v.RangeEnd,
		}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported task workload %q", store.ErrCorruptStoreState, workload)
	}
}

func encodeTaskResult(res domain.TaskResult) ([]byte, error) {
	if res == nil {
		return nil, nil
	}
	switch v := res.(type) {
	case workloads.CountPrimesResult:
		return json.Marshal(countPrimesResultJSON{PrimeCount: v.PrimeCount})
	default:
		return nil, fmt.Errorf("%w: unsupported task result %q", store.ErrInvalidStoreInput, res.WorkloadID())
	}
}

func decodeTaskResult(workload domain.WorkloadID, raw []byte) (domain.TaskResult, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	switch workload {
	case workloads.CountPrimesV1:
		var v countPrimesResultJSON
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("decode %s task result: %w", workload, err)
		}
		return workloads.CountPrimesResult{PrimeCount: v.PrimeCount}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported task result workload %q", store.ErrCorruptStoreState, workload)
	}
}

func encodeJobResult(res domain.JobResult) ([]byte, error) {
	if res == nil {
		return nil, nil
	}
	switch v := res.(type) {
	case workloads.CountPrimesJobResult:
		return json.Marshal(countPrimesResultJSON{PrimeCount: v.PrimeCount})
	default:
		return nil, fmt.Errorf("%w: unsupported job result %q", store.ErrInvalidStoreInput, res.WorkloadID())
	}
}

func decodeJobResult(workload domain.WorkloadID, raw []byte) (domain.JobResult, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	switch workload {
	case workloads.CountPrimesV1:
		var v countPrimesResultJSON
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("decode %s job result: %w", workload, err)
		}
		return workloads.CountPrimesJobResult{PrimeCount: v.PrimeCount}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported job result workload %q", store.ErrCorruptStoreState, workload)
	}
}

func parseJobState(s string) (domain.JobState, error) {
	switch s {
	case "pending":
		return domain.JobStatePending, nil
	case "running":
		return domain.JobStateRunning, nil
	case "completed":
		return domain.JobStateCompleted, nil
	case "failed":
		return domain.JobStateFailed, nil
	case "cancelled":
		return domain.JobStateCancelled, nil
	default:
		return domain.JobStateUnspecified, fmt.Errorf("%w: unknown job state %q", store.ErrCorruptStoreState, s)
	}
}

func parseTaskState(s string) (domain.TaskState, error) {
	switch s {
	case "pending":
		return domain.TaskStatePending, nil
	case "leased":
		return domain.TaskStateLeased, nil
	case "completed":
		return domain.TaskStateCompleted, nil
	case "failed":
		return domain.TaskStateFailed, nil
	case "cancelled":
		return domain.TaskStateCancelled, nil
	default:
		return domain.TaskStateUnspecified, fmt.Errorf("%w: unknown task state %q", store.ErrCorruptStoreState, s)
	}
}

func parseAttemptState(s string) (domain.AttemptState, error) {
	switch s {
	case "active":
		return domain.AttemptStateActive, nil
	case "completed":
		return domain.AttemptStateCompleted, nil
	case "failed":
		return domain.AttemptStateFailed, nil
	case "expired":
		return domain.AttemptStateExpired, nil
	case "revoked":
		return domain.AttemptStateRevoked, nil
	default:
		return domain.AttemptStateUnspecified, fmt.Errorf("%w: unknown attempt state %q", store.ErrCorruptStoreState, s)
	}
}

func parseSessionStatus(s string) (domain.SessionStatus, error) {
	switch s {
	case "active":
		return domain.SessionStatusActive, nil
	case "inactive":
		return domain.SessionStatusInactive, nil
	case "revoked":
		return domain.SessionStatusRevoked, nil
	default:
		return domain.SessionStatusUnspecified, fmt.Errorf("%w: unknown session status %q", store.ErrCorruptStoreState, s)
	}
}

func parseFailureCode(s string) domain.FailureCode {
	switch s {
	case "invalid_input":
		return domain.FailureCodeInvalidInput
	case "execution_error":
		return domain.FailureCodeExecutionError
	case "deadline_exceeded":
		return domain.FailureCodeDeadlineExceeded
	case "lease_expired":
		return domain.FailureCodeLeaseExpired
	case "cancelled":
		return domain.FailureCodeCancelled
	case "worker_lost":
		return domain.FailureCodeWorkerLost
	case "internal":
		return domain.FailureCodeInternal
	default:
		return domain.FailureCodeUnspecified
	}
}

func failureToNullable(f *domain.Failure) (*string, *string, *bool) {
	if f == nil {
		return nil, nil, nil
	}
	c := f.Code.String()
	m := f.Message
	r := f.Retryable
	return &c, &m, &r
}

func nullableToFailure(code, msg *string, retryable *bool) *domain.Failure {
	if code == nil {
		return nil
	}
	f := &domain.Failure{
		Code: parseFailureCode(*code),
	}
	if msg != nil {
		f.Message = *msg
	}
	if retryable != nil {
		f.Retryable = *retryable
	}
	return f
}
