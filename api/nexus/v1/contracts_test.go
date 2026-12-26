package nexusv1

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestEnumZeroValuesAreUnspecified(t *testing.T) {
	if got := JobState(0); got != JobState_JOB_STATE_UNSPECIFIED {
		t.Fatalf("JobState(0) = %v, want JOB_STATE_UNSPECIFIED", got)
	}
	if got := TaskState(0); got != TaskState_TASK_STATE_UNSPECIFIED {
		t.Fatalf("TaskState(0) = %v, want TASK_STATE_UNSPECIFIED", got)
	}
	if got := AttemptState(0); got != AttemptState_ATTEMPT_STATE_UNSPECIFIED {
		t.Fatalf("AttemptState(0) = %v, want ATTEMPT_STATE_UNSPECIFIED", got)
	}
	if got := FailureCode(0); got != FailureCode_FAILURE_CODE_UNSPECIFIED {
		t.Fatalf("FailureCode(0) = %v, want FAILURE_CODE_UNSPECIFIED", got)
	}
}

func TestRPCServiceDefinitions(t *testing.T) {
	if JobService_ServiceDesc.ServiceName != "nexus.v1.JobService" {
		t.Fatalf("unexpected JobService name: %q", JobService_ServiceDesc.ServiceName)
	}
	wantJobMethods := []string{"SubmitJob", "GetJob", "CancelJob", "ListJobs", "ListClientActivity"}
	if len(JobService_ServiceDesc.Methods) != len(wantJobMethods) {
		t.Fatalf("JobService methods = %d, want %d", len(JobService_ServiceDesc.Methods), len(wantJobMethods))
	}
	for i, name := range wantJobMethods {
		if JobService_ServiceDesc.Methods[i].MethodName != name {
			t.Fatalf("JobService method[%d] = %q, want %q", i, JobService_ServiceDesc.Methods[i].MethodName, name)
		}
	}

	if WorkerService_ServiceDesc.ServiceName != "nexus.v1.WorkerService" {
		t.Fatalf("unexpected WorkerService name: %q", WorkerService_ServiceDesc.ServiceName)
	}
	wantWorkerMethods := []string{"RegisterWorker", "Heartbeat", "ClaimTask", "RenewLease", "ReportResult"}
	if len(WorkerService_ServiceDesc.Methods) != len(wantWorkerMethods) {
		t.Fatalf("WorkerService methods = %d, want %d", len(WorkerService_ServiceDesc.Methods), len(wantWorkerMethods))
	}
	for i, name := range wantWorkerMethods {
		if WorkerService_ServiceDesc.Methods[i].MethodName != name {
			t.Fatalf("WorkerService method[%d] = %q, want %q", i, WorkerService_ServiceDesc.Methods[i].MethodName, name)
		}
	}

	if ManagementService_ServiceDesc.ServiceName != "nexus.v1.ManagementService" {
		t.Fatalf("unexpected ManagementService name: %q", ManagementService_ServiceDesc.ServiceName)
	}
	wantMgmtMethods := []string{"GetControllerInfo", "GetClusterSummary", "ListWorkers", "GetWorker", "ListClusterActivity"}
	if len(ManagementService_ServiceDesc.Methods) != len(wantMgmtMethods) {
		t.Fatalf("ManagementService methods = %d, want %d", len(ManagementService_ServiceDesc.Methods), len(wantMgmtMethods))
	}
	for i, name := range wantMgmtMethods {
		if ManagementService_ServiceDesc.Methods[i].MethodName != name {
			t.Fatalf("ManagementService method[%d] = %q, want %q", i, ManagementService_ServiceDesc.Methods[i].MethodName, name)
		}
	}
}

func TestSubmitJobAndGetJobRoundTrip(t *testing.T) {
	req := &SubmitJobRequest{
		RequestId: "req-001",
		Workload:  "count_primes_v1",
		ChunkSize: 25000,
		Params: &SubmitJobRequest_CountPrimes{
			CountPrimes: &CountPrimesParams{
				RangeStart: 1,
				RangeEnd:   100000,
			},
		},
	}

	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatalf("marshal SubmitJobRequest: %v", err)
	}

	var decodedReq SubmitJobRequest
	if err := proto.Unmarshal(raw, &decodedReq); err != nil {
		t.Fatalf("unmarshal SubmitJobRequest: %v", err)
	}
	if !proto.Equal(req, &decodedReq) {
		t.Fatalf("round-trip mismatch: got %v, want %v", &decodedReq, req)
	}
	if decodedReq.GetCountPrimes().GetRangeStart() != 1 || decodedReq.GetCountPrimes().GetRangeEnd() != 100000 {
		t.Fatalf("unexpected count_primes params: %+v", decodedReq.GetCountPrimes())
	}

	now := timestamppb.New(time.Unix(1700000000, 0).UTC())
	resp := &GetJobResponse{
		JobId:     "job-001",
		RequestId: "req-001",
		Workload:  "count_primes_v1",
		State:     JobState_JOB_STATE_COMPLETED,
		Progress: &JobProgress{
			TotalTasks:     4,
			CompletedTasks: 4,
		},
		CreatedAt:   now,
		UpdatedAt:   now,
		CompletedAt: now,
		Outcome: &GetJobResponse_Result{
			Result: &JobResult{
				Output: &JobResult_CountPrimes{
					CountPrimes: &CountPrimesResult{
						PrimeCount: 9592,
					},
				},
			},
		},
	}

	rawResp, err := proto.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal GetJobResponse: %v", err)
	}
	var decodedResp GetJobResponse
	if err := proto.Unmarshal(rawResp, &decodedResp); err != nil {
		t.Fatalf("unmarshal GetJobResponse: %v", err)
	}
	if !proto.Equal(resp, &decodedResp) {
		t.Fatalf("GetJobResponse round-trip mismatch")
	}
	if decodedResp.GetResult().GetCountPrimes().GetPrimeCount() != 9592 {
		t.Fatalf("unexpected prime count: %d", decodedResp.GetResult().GetCountPrimes().GetPrimeCount())
	}
}

func TestClaimTaskAndReportResultOneofContracts(t *testing.T) {
	expires := timestamppb.New(time.Unix(1700000015, 0).UTC())

	assigned := &ClaimTaskResponse{
		Outcome: &ClaimTaskResponse_Assignment{
			Assignment: &TaskAssignment{
				TaskId:          "task-1",
				JobId:           "job-1",
				AttemptId:       "attempt-1",
				AttemptNumber:   1,
				SlotId:          "slot-0",
				Workload:        "count_primes_v1",
				LeaseDuration:   durationpb.New(15 * time.Second),
				LeaseExpiresAt:  expires,
				AttemptDeadline: durationpb.New(60 * time.Second),
				Params: &TaskAssignment_CountPrimes{
					CountPrimes: &CountPrimesParams{
						RangeStart: 1,
						RangeEnd:   25000,
					},
				},
			},
		},
	}
	if _, ok := assigned.GetOutcome().(*ClaimTaskResponse_Assignment); !ok {
		t.Fatal("expected TaskAssignment outcome")
	}

	noWork := &ClaimTaskResponse{
		Outcome: &ClaimTaskResponse_NoWork{
			NoWork: &NoWork{
				RetryDelay: durationpb.New(1 * time.Second),
				Reason:     "no compatible tasks available",
			},
		},
	}
	if _, ok := noWork.GetOutcome().(*ClaimTaskResponse_NoWork); !ok {
		t.Fatal("expected NoWork outcome")
	}

	successReport := &ReportResultRequest{
		WorkerId:  "worker-1",
		SessionId: "session-1",
		TaskId:    "task-1",
		AttemptId: "attempt-1",
		Outcome: &ReportResultRequest_Result{
			Result: &TaskResult{
				Output: &TaskResult_CountPrimes{
					CountPrimes: &CountPrimesResult{PrimeCount: 2762},
				},
			},
		},
	}
	rawSuccess, err := proto.Marshal(successReport)
	if err != nil {
		t.Fatalf("marshal success ReportResultRequest: %v", err)
	}
	var decodedSuccess ReportResultRequest
	if err := proto.Unmarshal(rawSuccess, &decodedSuccess); err != nil {
		t.Fatalf("unmarshal success ReportResultRequest: %v", err)
	}
	if decodedSuccess.GetResult().GetCountPrimes().GetPrimeCount() != 2762 {
		t.Fatalf("unexpected task prime count: %d", decodedSuccess.GetResult().GetCountPrimes().GetPrimeCount())
	}

	failureReport := &ReportResultRequest{
		WorkerId:  "worker-1",
		SessionId: "session-1",
		TaskId:    "task-1",
		AttemptId: "attempt-1",
		Outcome: &ReportResultRequest_Failure{
			Failure: &TaskFailure{
				Code:      FailureCode_FAILURE_CODE_EXECUTION_ERROR,
				Message:   "simulated failure",
				Retryable: true,
			},
		},
	}
	rawFailure, err := proto.Marshal(failureReport)
	if err != nil {
		t.Fatalf("marshal failure ReportResultRequest: %v", err)
	}
	var decodedFailure ReportResultRequest
	if err := proto.Unmarshal(rawFailure, &decodedFailure); err != nil {
		t.Fatalf("unmarshal failure ReportResultRequest: %v", err)
	}
	if decodedFailure.GetFailure().GetCode() != FailureCode_FAILURE_CODE_EXECUTION_ERROR || !decodedFailure.GetFailure().GetRetryable() {
		t.Fatalf("unexpected failure payload: %+v", decodedFailure.GetFailure())
	}
}

func TestStableFieldNumbers(t *testing.T) {
	assertFieldNumbers(t, (&SubmitJobRequest{}).ProtoReflect().Descriptor(), map[string]protoreflect.FieldNumber{
		"request_id":   1,
		"workload":     2,
		"chunk_size":   3,
		"count_primes": 10,
	})
	assertFieldNumbers(t, (&CountPrimesParams{}).ProtoReflect().Descriptor(), map[string]protoreflect.FieldNumber{
		"range_start": 1,
		"range_end":   2,
	})
	assertFieldNumbers(t, (&ReportResultRequest{}).ProtoReflect().Descriptor(), map[string]protoreflect.FieldNumber{
		"worker_id":  1,
		"session_id": 2,
		"task_id":    3,
		"attempt_id": 4,
		"result":     10,
		"failure":    11,
	})
}

func assertFieldNumbers(t *testing.T, desc protoreflect.MessageDescriptor, want map[string]protoreflect.FieldNumber) {
	t.Helper()
	fields := desc.Fields()
	for name, num := range want {
		f := fields.ByName(protoreflect.Name(name))
		if f == nil {
			t.Fatalf("%s missing field %q", desc.FullName(), name)
		}
		if f.Number() != num {
			t.Fatalf("%s.%s field number = %d, want %d", desc.FullName(), name, f.Number(), num)
		}
	}
}
