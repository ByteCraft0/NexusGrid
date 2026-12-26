package controller

import (
	"fmt"
	"sort"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func truncateStatusMessage(msg string, maxBytes int) string {
	if maxBytes <= 0 || len(msg) <= maxBytes {
		return msg
	}
	if maxBytes <= 3 {
		return msg[:maxBytes]
	}
	return msg[:maxBytes-3] + "..."
}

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

func toProtoTaskState(s domain.TaskState) nexusv1.TaskState {
	switch s {
	case domain.TaskStatePending:
		return nexusv1.TaskState_TASK_STATE_PENDING
	case domain.TaskStateLeased:
		return nexusv1.TaskState_TASK_STATE_LEASED
	case domain.TaskStateCompleted:
		return nexusv1.TaskState_TASK_STATE_COMPLETED
	case domain.TaskStateFailed:
		return nexusv1.TaskState_TASK_STATE_FAILED
	case domain.TaskStateCancelled:
		return nexusv1.TaskState_TASK_STATE_CANCELLED
	default:
		return nexusv1.TaskState_TASK_STATE_UNSPECIFIED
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

func toProtoGetJobResponse(job *domain.Job, tasks []*domain.Task, atts map[domain.AttemptID]*domain.Attempt) (*nexusv1.GetJobResponse, error) {
	resp := &nexusv1.GetJobResponse{
		JobId:     string(job.ID),
		RequestId: string(job.RequestID),
		Workload:  string(job.Workload),
		State:     toProtoJobState(job.State),
		OwnerId:   string(job.OwnerID),
		Progress: &nexusv1.JobProgress{
			TotalTasks:     job.Progress.TotalTasks,
			PendingTasks:   job.Progress.PendingTasks,
			LeasedTasks:    job.Progress.LeasedTasks,
			CompletedTasks: job.Progress.CompletedTasks,
			FailedTasks:    job.Progress.FailedTasks,
			CancelledTasks: job.Progress.CancelledTasks,
			RetryingTasks:  job.Progress.RetryingTasks,
			TotalAttempts:  job.Progress.TotalAttempts,
		},
		CreatedAt: timestamppb.New(job.CreatedAt),
	}
	if cpSpec, ok := job.Input.(workloads.CountPrimesSpec); ok {
		resp.CountPrimesParams = &nexusv1.CountPrimesParams{
			RangeStart: cpSpec.RangeStart,
			RangeEnd:   cpSpec.RangeEnd,
		}
		resp.ChunkSize = cpSpec.ChunkSize
	}
	if !job.UpdatedAt.IsZero() {
		resp.UpdatedAt = timestamppb.New(job.UpdatedAt)
	} else {
		resp.UpdatedAt = timestamppb.New(job.CreatedAt)
	}
	if job.CompletedAt != nil {
		resp.CompletedAt = timestamppb.New(*job.CompletedAt)
	}

	if len(tasks) > 0 {
		resp.Tasks = make([]*nexusv1.TaskStatus, 0, len(tasks))
		for _, t := range tasks {
			ts := &nexusv1.TaskStatus{
				TaskId:           string(t.ID),
				State:            toProtoTaskState(t.State),
				AttemptCount:     t.AttemptCount,
				CurrentAttemptId: string(t.CurrentAttemptID),
				CreatedAt:        timestamppb.New(t.CreatedAt),
			}
			if t.CompletedAt != nil {
				ts.CompletedAt = timestamppb.New(*t.CompletedAt)
			}
			if cpIn, ok := t.Input.(workloads.CountPrimesTaskInput); ok {
				ts.CountPrimesParams = &nexusv1.CountPrimesParams{
					RangeStart: cpIn.RangeStart,
					RangeEnd:   cpIn.RangeEnd,
				}
			}
			if cpOut, ok := t.Result.(workloads.CountPrimesResult); ok {
				ts.CountPrimesResult = &nexusv1.CountPrimesResult{
					PrimeCount: cpOut.PrimeCount,
				}
			}
			var refAttemptID domain.AttemptID
			if t.CurrentAttemptID != "" {
				refAttemptID = t.CurrentAttemptID
			} else if len(t.AttemptHistory) > 0 {
				refAttemptID = t.AttemptHistory[len(t.AttemptHistory)-1]
			}
			if refAttemptID != "" && atts != nil {
				if att := atts[refAttemptID]; att != nil {
					ts.WorkerId = string(att.WorkerID)
					ts.SessionId = string(att.SessionID)
				}
			}
			if atts != nil && len(t.AttemptHistory) > 0 {
				attList := make([]*domain.Attempt, 0, len(t.AttemptHistory))
				for _, attID := range t.AttemptHistory {
					if att := atts[attID]; att != nil {
						attList = append(attList, att)
					}
				}
				sort.Slice(attList, func(i, j int) bool {
					return attList[i].AttemptNumber < attList[j].AttemptNumber
				})
				for _, att := range attList {
					ts.Attempts = append(ts.Attempts, toProtoAttemptSummary(att))
				}
			}
			if t.RetryReadyAt != nil {
				ts.RetryReadyAt = timestamppb.New(*t.RetryReadyAt)
			}
			if fail := t.Failure; fail != nil {
				ts.LastFailure = &nexusv1.TaskFailure{
					Code:      toProtoFailureCode(fail.Code),
					Message:   truncateStatusMessage(fail.Message, 512),
					Retryable: fail.Retryable,
				}
			} else if fail := t.LastFailure; fail != nil {
				ts.LastFailure = &nexusv1.TaskFailure{
					Code:      toProtoFailureCode(fail.Code),
					Message:   truncateStatusMessage(fail.Message, 512),
					Retryable: fail.Retryable,
				}
			}
			resp.Tasks = append(resp.Tasks, ts)
		}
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

func toProtoAttemptState(s domain.AttemptState) nexusv1.AttemptState {
	switch s {
	case domain.AttemptStateActive:
		return nexusv1.AttemptState_ATTEMPT_STATE_ACTIVE
	case domain.AttemptStateCompleted:
		return nexusv1.AttemptState_ATTEMPT_STATE_COMPLETED
	case domain.AttemptStateFailed:
		return nexusv1.AttemptState_ATTEMPT_STATE_FAILED
	case domain.AttemptStateExpired:
		return nexusv1.AttemptState_ATTEMPT_STATE_EXPIRED
	case domain.AttemptStateRevoked:
		return nexusv1.AttemptState_ATTEMPT_STATE_REVOKED
	default:
		return nexusv1.AttemptState_ATTEMPT_STATE_UNSPECIFIED
	}
}

func toProtoSessionStatus(s domain.SessionStatus) nexusv1.SessionStatus {
	switch s {
	case domain.SessionStatusActive:
		return nexusv1.SessionStatus_SESSION_STATUS_ACTIVE
	case domain.SessionStatusInactive:
		return nexusv1.SessionStatus_SESSION_STATUS_INACTIVE
	case domain.SessionStatusRevoked:
		return nexusv1.SessionStatus_SESSION_STATUS_REVOKED
	default:
		return nexusv1.SessionStatus_SESSION_STATUS_UNSPECIFIED
	}
}

func fromProtoSessionStatus(s nexusv1.SessionStatus) (domain.SessionStatus, error) {
	switch s {
	case nexusv1.SessionStatus_SESSION_STATUS_UNSPECIFIED:
		return domain.SessionStatusUnspecified, nil
	case nexusv1.SessionStatus_SESSION_STATUS_ACTIVE:
		return domain.SessionStatusActive, nil
	case nexusv1.SessionStatus_SESSION_STATUS_INACTIVE:
		return domain.SessionStatusInactive, nil
	case nexusv1.SessionStatus_SESSION_STATUS_REVOKED:
		return domain.SessionStatusRevoked, nil
	default:
		return domain.SessionStatusUnspecified, fmt.Errorf("unsupported session status %v", s)
	}
}

func fromProtoJobStateFilter(s nexusv1.JobState) (domain.JobState, error) {
	switch s {
	case nexusv1.JobState_JOB_STATE_UNSPECIFIED:
		return domain.JobStateUnspecified, nil
	case nexusv1.JobState_JOB_STATE_PENDING:
		return domain.JobStatePending, nil
	case nexusv1.JobState_JOB_STATE_RUNNING:
		return domain.JobStateRunning, nil
	case nexusv1.JobState_JOB_STATE_COMPLETED:
		return domain.JobStateCompleted, nil
	case nexusv1.JobState_JOB_STATE_FAILED:
		return domain.JobStateFailed, nil
	case nexusv1.JobState_JOB_STATE_CANCELLED:
		return domain.JobStateCancelled, nil
	default:
		return domain.JobStateUnspecified, fmt.Errorf("unsupported job state filter %v", s)
	}
}

func fromProtoActivitySeverity(s nexusv1.ActivitySeverity) (string, error) {
	switch s {
	case nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_UNSPECIFIED:
		return "", nil
	case nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_INFO:
		return "info", nil
	case nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_WARNING:
		return "warning", nil
	case nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_ERROR:
		return "error", nil
	default:
		return "", fmt.Errorf("unsupported activity severity %v", s)
	}
}

func toProtoAttemptSummary(att *domain.Attempt) *nexusv1.AttemptSummary {
	out := &nexusv1.AttemptSummary{
		AttemptId:      string(att.ID),
		AttemptNumber:  att.AttemptNumber,
		WorkerId:       string(att.WorkerID),
		SessionId:      string(att.SessionID),
		SlotId:         string(att.SlotID),
		State:          toProtoAttemptState(att.State),
		CreatedAt:      timestamppb.New(att.CreatedAt),
		UpdatedAt:      timestamppb.New(att.UpdatedAt),
		LeaseExpiresAt: timestamppb.New(att.LeaseExpiresAt),
		HardDeadline:   timestamppb.New(att.HardDeadline),
		PrincipalId:    string(att.PrincipalID),
	}
	if att.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(*att.CompletedAt)
	}
	if cpRes, ok := att.Result.(workloads.CountPrimesResult); ok {
		out.Result = &nexusv1.TaskResult{
			Output: &nexusv1.TaskResult_CountPrimes{
				CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: cpRes.PrimeCount},
			},
		}
	}
	if att.Failure != nil {
		out.Failure = &nexusv1.TaskFailure{
			Code:      toProtoFailureCode(att.Failure.Code),
			Message:   truncateStatusMessage(att.Failure.Message, 512),
			Retryable: att.Failure.Retryable,
		}
	}
	if att.ReportedFailure != nil {
		out.ReportedFailure = &nexusv1.TaskFailure{
			Code:      toProtoFailureCode(att.ReportedFailure.Code),
			Message:   truncateStatusMessage(att.ReportedFailure.Message, 512),
			Retryable: att.ReportedFailure.Retryable,
		}
	}
	return out
}

func toProtoJobSummary(job *domain.Job) (*nexusv1.JobSummary, error) {
	js := &nexusv1.JobSummary{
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
			RetryingTasks:  job.Progress.RetryingTasks,
			TotalAttempts:  job.Progress.TotalAttempts,
		},
		CreatedAt: timestamppb.New(job.CreatedAt),
		UpdatedAt: timestamppb.New(job.UpdatedAt),
	}
	if job.CompletedAt != nil {
		js.CompletedAt = timestamppb.New(*job.CompletedAt)
	}
	if cpSpec, ok := job.Input.(workloads.CountPrimesSpec); ok {
		js.ChunkSize = cpSpec.ChunkSize
		js.CountPrimesParams = &nexusv1.CountPrimesParams{
			RangeStart: cpSpec.RangeStart,
			RangeEnd:   cpSpec.RangeEnd,
		}
	}
	if job.Result != nil {
		cpRes, ok := job.Result.(workloads.CountPrimesJobResult)
		if !ok {
			return nil, fmt.Errorf("unsupported job result type %T", job.Result)
		}
		js.Outcome = &nexusv1.JobSummary_Result{
			Result: &nexusv1.JobResult{
				Output: &nexusv1.JobResult_CountPrimes{
					CountPrimes: &nexusv1.CountPrimesResult{PrimeCount: cpRes.PrimeCount},
				},
			},
		}
	} else if job.Failure != nil {
		js.Outcome = &nexusv1.JobSummary_Failure{
			Failure: &nexusv1.JobFailure{
				Code:    toProtoFailureCode(job.Failure.Code),
				Message: truncateStatusMessage(job.Failure.Message, 512),
			},
		}
	}
	return js, nil
}

func toProtoWorkerSummary(w store.WorkerView) *nexusv1.WorkerSummary {
	sess := w.Session
	avail := sess.TotalSlots - sess.OccupiedSlots
	if avail < 0 {
		avail = 0
	}
	wls := make([]string, len(sess.SupportedWorkloads))
	for i, wl := range sess.SupportedWorkloads {
		wls[i] = string(wl)
	}
	jobIDs := make([]string, len(w.ActiveJobIDs))
	for i, jid := range w.ActiveJobIDs {
		jobIDs[i] = string(jid)
	}
	principalURI := ""
	if pID := string(sess.PrincipalID); len(pID) > len("worker:") && pID[:7] == "worker:" {
		principalURI = "nexusgrid://worker/" + pID[7:]
	}
	return &nexusv1.WorkerSummary{
		WorkerId:           string(sess.WorkerID),
		PrincipalId:        string(sess.PrincipalID),
		PrincipalUri:       principalURI,
		SessionId:          string(sess.SessionID),
		Status:             toProtoSessionStatus(sess.Status),
		ActivityState:      w.ActivityState,
		TotalSlots:         sess.TotalSlots,
		OccupiedSlots:      sess.OccupiedSlots,
		AvailableSlots:     avail,
		SupportedWorkloads: wls,
		RegisteredAt:       timestamppb.New(sess.RegisteredAt),
		LastHeartbeatAt:    timestamppb.New(sess.LastHeartbeatAt),
		ActiveJobIds:       jobIDs,
	}
}

func toProtoActivityEvents(events []store.ActivityRecord) []*nexusv1.ActivityEvent {
	out := make([]*nexusv1.ActivityEvent, 0, len(events))
	for _, ev := range events {
		sev := nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_INFO
		switch ev.Severity {
		case "warning":
			sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_WARNING
		case "error":
			sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_ERROR
		}
		src := nexusv1.ActivitySource_ACTIVITY_SOURCE_AUTHORITATIVE
		if ev.Source == "derived" {
			src = nexusv1.ActivitySource_ACTIVITY_SOURCE_DERIVED
		}
		out = append(out, &nexusv1.ActivityEvent{
			EventId:   ev.EventID,
			EventType: ev.EventType,
			Severity:  sev,
			Source:    src,
			Timestamp: timestamppb.New(ev.Timestamp),
			JobId:     string(ev.JobID),
			TaskId:    string(ev.TaskID),
			AttemptId: string(ev.AttemptID),
			WorkerId:  string(ev.WorkerID),
			SessionId: string(ev.SessionID),
			Summary:   ev.Summary,
			Detail:    truncateStatusMessage(ev.Detail, 512),
		})
	}
	return out
}
