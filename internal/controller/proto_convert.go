package controller

import (
	"fmt"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func toProtoJobState(s domain.JobState) nexusv1.JobState {
	switch s {
	case domain.JobStatePending:
		return nexusv1.JobState_JOB_STATE_PENDING
	case domain.JobStateRunning:
		return nexusv1.JobState_JOB_STATE_RUNNING
	case domain.JobStateCompleted:
		return nexusv1.JobState_JOB_STATE_COMPLETED
	case domain.JobStateFailed:
		return nexusv1.JobState_JOB_STATE_FAILED
	case domain.JobStateCancelled:
		return nexusv1.JobState_JOB_STATE_CANCELLED
	default:
		return nexusv1.JobState_JOB_STATE_UNSPECIFIED
	}
}

func toProtoFailureCode(c domain.FailureCode) nexusv1.FailureCode {
	switch c {
	case domain.FailureCodeInvalidInput:
		return nexusv1.FailureCode_FAILURE_CODE_INVALID_INPUT
	case domain.FailureCodeExecutionError:
		return nexusv1.FailureCode_FAILURE_CODE_EXECUTION_ERROR
	case domain.FailureCodeDeadlineExceeded:
		return nexusv1.FailureCode_FAILURE_CODE_DEADLINE_EXCEEDED
	case domain.FailureCodeLeaseExpired:
		return nexusv1.FailureCode_FAILURE_CODE_LEASE_EXPIRED
	case domain.FailureCodeCancelled:
		return nexusv1.FailureCode_FAILURE_CODE_CANCELLED
	case domain.FailureCodeWorkerLost:
		return nexusv1.FailureCode_FAILURE_CODE_WORKER_LOST
	case domain.FailureCodeInternal:
		return nexusv1.FailureCode_FAILURE_CODE_INTERNAL
	default:
		return nexusv1.FailureCode_FAILURE_CODE_UNSPECIFIED
	}
}

func fromProtoFailureCode(c nexusv1.FailureCode) domain.FailureCode {
	switch c {
	case nexusv1.FailureCode_FAILURE_CODE_INVALID_INPUT:
		return domain.FailureCodeInvalidInput
	case nexusv1.FailureCode_FAILURE_CODE_EXECUTION_ERROR:
		return domain.FailureCodeExecutionError
	case nexusv1.FailureCode_FAILURE_CODE_DEADLINE_EXCEEDED:
		return domain.FailureCodeDeadlineExceeded
	case nexusv1.FailureCode_FAILURE_CODE_LEASE_EXPIRED:
		return domain.FailureCodeLeaseExpired
	case nexusv1.FailureCode_FAILURE_CODE_CANCELLED:
		return domain.FailureCodeCancelled
	case nexusv1.FailureCode_FAILURE_CODE_WORKER_LOST:
		return domain.FailureCodeWorkerLost
	case nexusv1.FailureCode_FAILURE_CODE_INTERNAL:
		return domain.FailureCodeInternal
	default:
		return domain.FailureCodeUnspecified
	}
}

func toProtoGetJobResponse(job *domain.Job) (*nexusv1.GetJobResponse, error) {
	resp := &nexusv1.GetJobResponse{
		JobId:     string(job.ID),
		RequestId: string(job.RequestID),
		Workload:  string(job.Workload),
		State:     toProtoJobState(job.State),
		Progress: &nexusv1.JobProgress{
			TotalTasks:     job.Progress.TotalTasks,
			PendingTasks:   job.Progress.PendingTasks,
			LeasedTasks:    job.Progress.LeasedTasks,
			CompletedTasks: job.Progress.CompletedTasks,
			FailedTasks:    job.Progress.FailedTasks,
			CancelledTasks: job.Progress.CancelledTasks,
		},
		CreatedAt: timestamppb.New(job.CreatedAt),
	}
	if !job.UpdatedAt.IsZero() {
		resp.UpdatedAt = timestamppb.New(job.UpdatedAt)
	} else {
		resp.UpdatedAt = timestamppb.New(job.CreatedAt)
	}
	if job.CompletedAt != nil {
		resp.CompletedAt = timestamppb.New(*job.CompletedAt)
	}

	if job.Result != nil {
		cpRes, ok := job.Result.(workloads.CountPrimesJobResult)
		if !ok {
			return nil, fmt.Errorf("unsupported job result type %T", job.Result)
		}
		resp.Outcome = &nexusv1.GetJobResponse_Result{
			Result: &nexusv1.JobResult{
				Output: &nexusv1.JobResult_CountPrimes{
					CountPrimes: &nexusv1.CountPrimesResult{
						PrimeCount: cpRes.PrimeCount,
					},
				},
			},
		}
	} else if job.Failure != nil {
		resp.Outcome = &nexusv1.GetJobResponse_Failure{
			Failure: &nexusv1.JobFailure{
				Code:    toProtoFailureCode(job.Failure.Code),
				Message: job.Failure.Message,
			},
		}
	}

	return resp, nil
}

func toProtoTaskAssignment(task *domain.Task, att *domain.Attempt, leaseDur, attemptDeadline time.Duration) (*nexusv1.TaskAssignment, error) {
	cpIn, ok := task.Input.(workloads.CountPrimesTaskInput)
	if !ok {
		return nil, fmt.Errorf("unsupported task input type %T", task.Input)
	}
	return &nexusv1.TaskAssignment{
		TaskId:          string(task.ID),
		JobId:           string(task.JobID),
		AttemptId:       string(att.ID),
		AttemptNumber:   att.AttemptNumber,
		SlotId:          string(att.SlotID),
		Workload:        string(task.Workload),
		LeaseDuration:   durationpb.New(leaseDur),
		LeaseExpiresAt:  timestamppb.New(att.LeaseExpiresAt),
		AttemptDeadline: durationpb.New(attemptDeadline),
		Params: &nexusv1.TaskAssignment_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{
				RangeStart: cpIn.RangeStart,
				RangeEnd:   cpIn.RangeEnd,
			},
		},
	}, nil
}
