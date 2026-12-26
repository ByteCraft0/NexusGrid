import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from nexusgrid._proto.nexus.v1 import types_pb2 as _types_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SubmitJobRequest(_message.Message):
    __slots__ = ("request_id", "workload", "chunk_size", "count_primes")
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    WORKLOAD_FIELD_NUMBER: _ClassVar[int]
    CHUNK_SIZE_FIELD_NUMBER: _ClassVar[int]
    COUNT_PRIMES_FIELD_NUMBER: _ClassVar[int]
    request_id: str
    workload: str
    chunk_size: int
    count_primes: _types_pb2.CountPrimesParams
    def __init__(self, request_id: _Optional[str] = ..., workload: _Optional[str] = ..., chunk_size: _Optional[int] = ..., count_primes: _Optional[_Union[_types_pb2.CountPrimesParams, _Mapping]] = ...) -> None: ...

class SubmitJobResponse(_message.Message):
    __slots__ = ("job_id", "state", "created_at", "deduplicated")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    DEDUPLICATED_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    state: _types_pb2.JobState
    created_at: _timestamp_pb2.Timestamp
    deduplicated: bool
    def __init__(self, job_id: _Optional[str] = ..., state: _Optional[_Union[_types_pb2.JobState, str]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., deduplicated: _Optional[bool] = ...) -> None: ...

class GetJobRequest(_message.Message):
    __slots__ = ("job_id", "summary_only", "task_offset", "max_tasks")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_ONLY_FIELD_NUMBER: _ClassVar[int]
    TASK_OFFSET_FIELD_NUMBER: _ClassVar[int]
    MAX_TASKS_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    summary_only: bool
    task_offset: int
    max_tasks: int
    def __init__(self, job_id: _Optional[str] = ..., summary_only: _Optional[bool] = ..., task_offset: _Optional[int] = ..., max_tasks: _Optional[int] = ...) -> None: ...

class GetJobResponse(_message.Message):
    __slots__ = ("job_id", "request_id", "workload", "state", "progress", "created_at", "updated_at", "completed_at", "result", "failure", "tasks", "tasks_truncated", "next_task_offset", "count_primes_params", "chunk_size", "owner_id")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    WORKLOAD_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    TASKS_FIELD_NUMBER: _ClassVar[int]
    TASKS_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    NEXT_TASK_OFFSET_FIELD_NUMBER: _ClassVar[int]
    COUNT_PRIMES_PARAMS_FIELD_NUMBER: _ClassVar[int]
    CHUNK_SIZE_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    request_id: str
    workload: str
    state: _types_pb2.JobState
    progress: _types_pb2.JobProgress
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    completed_at: _timestamp_pb2.Timestamp
    result: _types_pb2.JobResult
    failure: _types_pb2.JobFailure
    tasks: _containers.RepeatedCompositeFieldContainer[TaskStatus]
    tasks_truncated: bool
    next_task_offset: int
    count_primes_params: _types_pb2.CountPrimesParams
    chunk_size: int
    owner_id: str
    def __init__(self, job_id: _Optional[str] = ..., request_id: _Optional[str] = ..., workload: _Optional[str] = ..., state: _Optional[_Union[_types_pb2.JobState, str]] = ..., progress: _Optional[_Union[_types_pb2.JobProgress, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., result: _Optional[_Union[_types_pb2.JobResult, _Mapping]] = ..., failure: _Optional[_Union[_types_pb2.JobFailure, _Mapping]] = ..., tasks: _Optional[_Iterable[_Union[TaskStatus, _Mapping]]] = ..., tasks_truncated: _Optional[bool] = ..., next_task_offset: _Optional[int] = ..., count_primes_params: _Optional[_Union[_types_pb2.CountPrimesParams, _Mapping]] = ..., chunk_size: _Optional[int] = ..., owner_id: _Optional[str] = ...) -> None: ...

class AttemptSummary(_message.Message):
    __slots__ = ("attempt_id", "attempt_number", "worker_id", "session_id", "slot_id", "state", "created_at", "updated_at", "completed_at", "lease_expires_at", "hard_deadline", "result", "failure", "reported_failure", "principal_id")
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_NUMBER_FIELD_NUMBER: _ClassVar[int]
    WORKER_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    SLOT_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    LEASE_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    HARD_DEADLINE_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    REPORTED_FAILURE_FIELD_NUMBER: _ClassVar[int]
    PRINCIPAL_ID_FIELD_NUMBER: _ClassVar[int]
    attempt_id: str
    attempt_number: int
    worker_id: str
    session_id: str
    slot_id: str
    state: _types_pb2.AttemptState
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    completed_at: _timestamp_pb2.Timestamp
    lease_expires_at: _timestamp_pb2.Timestamp
    hard_deadline: _timestamp_pb2.Timestamp
    result: _types_pb2.TaskResult
    failure: _types_pb2.TaskFailure
    reported_failure: _types_pb2.TaskFailure
    principal_id: str
    def __init__(self, attempt_id: _Optional[str] = ..., attempt_number: _Optional[int] = ..., worker_id: _Optional[str] = ..., session_id: _Optional[str] = ..., slot_id: _Optional[str] = ..., state: _Optional[_Union[_types_pb2.AttemptState, str]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., lease_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., hard_deadline: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., result: _Optional[_Union[_types_pb2.TaskResult, _Mapping]] = ..., failure: _Optional[_Union[_types_pb2.TaskFailure, _Mapping]] = ..., reported_failure: _Optional[_Union[_types_pb2.TaskFailure, _Mapping]] = ..., principal_id: _Optional[str] = ...) -> None: ...

class TaskStatus(_message.Message):
    __slots__ = ("task_id", "state", "attempt_count", "current_attempt_id", "worker_id", "session_id", "retry_ready_at", "last_failure", "count_primes_params", "count_primes_result", "created_at", "completed_at", "attempts")
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_COUNT_FIELD_NUMBER: _ClassVar[int]
    CURRENT_ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    WORKER_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    RETRY_READY_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_FAILURE_FIELD_NUMBER: _ClassVar[int]
    COUNT_PRIMES_PARAMS_FIELD_NUMBER: _ClassVar[int]
    COUNT_PRIMES_RESULT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    state: _types_pb2.TaskState
    attempt_count: int
    current_attempt_id: str
    worker_id: str
    session_id: str
    retry_ready_at: _timestamp_pb2.Timestamp
    last_failure: _types_pb2.TaskFailure
    count_primes_params: _types_pb2.CountPrimesParams
    count_primes_result: _types_pb2.CountPrimesResult
    created_at: _timestamp_pb2.Timestamp
    completed_at: _timestamp_pb2.Timestamp
    attempts: _containers.RepeatedCompositeFieldContainer[AttemptSummary]
    def __init__(self, task_id: _Optional[str] = ..., state: _Optional[_Union[_types_pb2.TaskState, str]] = ..., attempt_count: _Optional[int] = ..., current_attempt_id: _Optional[str] = ..., worker_id: _Optional[str] = ..., session_id: _Optional[str] = ..., retry_ready_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_failure: _Optional[_Union[_types_pb2.TaskFailure, _Mapping]] = ..., count_primes_params: _Optional[_Union[_types_pb2.CountPrimesParams, _Mapping]] = ..., count_primes_result: _Optional[_Union[_types_pb2.CountPrimesResult, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., attempts: _Optional[_Iterable[_Union[AttemptSummary, _Mapping]]] = ...) -> None: ...

class CancelJobRequest(_message.Message):
    __slots__ = ("job_id", "reason")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    reason: str
    def __init__(self, job_id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class CancelJobResponse(_message.Message):
    __slots__ = ("job_id", "state", "cancelled_at")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CANCELLED_AT_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    state: _types_pb2.JobState
    cancelled_at: _timestamp_pb2.Timestamp
    def __init__(self, job_id: _Optional[str] = ..., state: _Optional[_Union[_types_pb2.JobState, str]] = ..., cancelled_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListJobsRequest(_message.Message):
    __slots__ = ("search", "state_filter", "page_size", "offset")
    SEARCH_FIELD_NUMBER: _ClassVar[int]
    STATE_FILTER_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    search: str
    state_filter: _types_pb2.JobState
    page_size: int
    offset: int
    def __init__(self, search: _Optional[str] = ..., state_filter: _Optional[_Union[_types_pb2.JobState, str]] = ..., page_size: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class JobSummary(_message.Message):
    __slots__ = ("job_id", "request_id", "workload", "state", "progress", "created_at", "updated_at", "completed_at", "chunk_size", "count_primes_params", "result", "failure")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    WORKLOAD_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    CHUNK_SIZE_FIELD_NUMBER: _ClassVar[int]
    COUNT_PRIMES_PARAMS_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    request_id: str
    workload: str
    state: _types_pb2.JobState
    progress: _types_pb2.JobProgress
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    completed_at: _timestamp_pb2.Timestamp
    chunk_size: int
    count_primes_params: _types_pb2.CountPrimesParams
    result: _types_pb2.JobResult
    failure: _types_pb2.JobFailure
    def __init__(self, job_id: _Optional[str] = ..., request_id: _Optional[str] = ..., workload: _Optional[str] = ..., state: _Optional[_Union[_types_pb2.JobState, str]] = ..., progress: _Optional[_Union[_types_pb2.JobProgress, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., chunk_size: _Optional[int] = ..., count_primes_params: _Optional[_Union[_types_pb2.CountPrimesParams, _Mapping]] = ..., result: _Optional[_Union[_types_pb2.JobResult, _Mapping]] = ..., failure: _Optional[_Union[_types_pb2.JobFailure, _Mapping]] = ...) -> None: ...

class JobStateCounts(_message.Message):
    __slots__ = ("total", "pending", "running", "completed", "failed", "cancelled")
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PENDING_FIELD_NUMBER: _ClassVar[int]
    RUNNING_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    CANCELLED_FIELD_NUMBER: _ClassVar[int]
    total: int
    pending: int
    running: int
    completed: int
    failed: int
    cancelled: int
    def __init__(self, total: _Optional[int] = ..., pending: _Optional[int] = ..., running: _Optional[int] = ..., completed: _Optional[int] = ..., failed: _Optional[int] = ..., cancelled: _Optional[int] = ...) -> None: ...

class ListJobsResponse(_message.Message):
    __slots__ = ("jobs", "total_count", "next_offset", "has_more", "state_counts")
    JOBS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    NEXT_OFFSET_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    STATE_COUNTS_FIELD_NUMBER: _ClassVar[int]
    jobs: _containers.RepeatedCompositeFieldContainer[JobSummary]
    total_count: int
    next_offset: int
    has_more: bool
    state_counts: JobStateCounts
    def __init__(self, jobs: _Optional[_Iterable[_Union[JobSummary, _Mapping]]] = ..., total_count: _Optional[int] = ..., next_offset: _Optional[int] = ..., has_more: _Optional[bool] = ..., state_counts: _Optional[_Union[JobStateCounts, _Mapping]] = ...) -> None: ...

class ActivityEvent(_message.Message):
    __slots__ = ("event_id", "event_type", "severity", "source", "timestamp", "job_id", "task_id", "attempt_id", "worker_id", "session_id", "summary", "detail")
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    WORKER_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    event_type: str
    severity: _types_pb2.ActivitySeverity
    source: _types_pb2.ActivitySource
    timestamp: _timestamp_pb2.Timestamp
    job_id: str
    task_id: str
    attempt_id: str
    worker_id: str
    session_id: str
    summary: str
    detail: str
    def __init__(self, event_id: _Optional[str] = ..., event_type: _Optional[str] = ..., severity: _Optional[_Union[_types_pb2.ActivitySeverity, str]] = ..., source: _Optional[_Union[_types_pb2.ActivitySource, str]] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., job_id: _Optional[str] = ..., task_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., worker_id: _Optional[str] = ..., session_id: _Optional[str] = ..., summary: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class ListClientActivityRequest(_message.Message):
    __slots__ = ("search", "severity_filter", "event_type", "since", "page_size", "offset")
    SEARCH_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FILTER_FIELD_NUMBER: _ClassVar[int]
    EVENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    search: str
    severity_filter: _types_pb2.ActivitySeverity
    event_type: str
    since: _timestamp_pb2.Timestamp
    page_size: int
    offset: int
    def __init__(self, search: _Optional[str] = ..., severity_filter: _Optional[_Union[_types_pb2.ActivitySeverity, str]] = ..., event_type: _Optional[str] = ..., since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., page_size: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListClientActivityResponse(_message.Message):
    __slots__ = ("events", "total_count", "next_offset", "has_more")
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    NEXT_OFFSET_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[ActivityEvent]
    total_count: int
    next_offset: int
    has_more: bool
    def __init__(self, events: _Optional[_Iterable[_Union[ActivityEvent, _Mapping]]] = ..., total_count: _Optional[int] = ..., next_offset: _Optional[int] = ..., has_more: _Optional[bool] = ...) -> None: ...
