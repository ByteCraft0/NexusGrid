from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class JobState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    JOB_STATE_UNSPECIFIED: _ClassVar[JobState]
    JOB_STATE_PENDING: _ClassVar[JobState]
    JOB_STATE_RUNNING: _ClassVar[JobState]
    JOB_STATE_COMPLETED: _ClassVar[JobState]
    JOB_STATE_FAILED: _ClassVar[JobState]
    JOB_STATE_CANCELLED: _ClassVar[JobState]

class TaskState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TASK_STATE_UNSPECIFIED: _ClassVar[TaskState]
    TASK_STATE_PENDING: _ClassVar[TaskState]
    TASK_STATE_LEASED: _ClassVar[TaskState]
    TASK_STATE_COMPLETED: _ClassVar[TaskState]
    TASK_STATE_FAILED: _ClassVar[TaskState]
    TASK_STATE_CANCELLED: _ClassVar[TaskState]

class AttemptState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ATTEMPT_STATE_UNSPECIFIED: _ClassVar[AttemptState]
    ATTEMPT_STATE_ACTIVE: _ClassVar[AttemptState]
    ATTEMPT_STATE_COMPLETED: _ClassVar[AttemptState]
    ATTEMPT_STATE_FAILED: _ClassVar[AttemptState]
    ATTEMPT_STATE_EXPIRED: _ClassVar[AttemptState]
    ATTEMPT_STATE_REVOKED: _ClassVar[AttemptState]

class FailureCode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FAILURE_CODE_UNSPECIFIED: _ClassVar[FailureCode]
    FAILURE_CODE_INVALID_INPUT: _ClassVar[FailureCode]
    FAILURE_CODE_EXECUTION_ERROR: _ClassVar[FailureCode]
    FAILURE_CODE_DEADLINE_EXCEEDED: _ClassVar[FailureCode]
    FAILURE_CODE_LEASE_EXPIRED: _ClassVar[FailureCode]
    FAILURE_CODE_CANCELLED: _ClassVar[FailureCode]
    FAILURE_CODE_WORKER_LOST: _ClassVar[FailureCode]
    FAILURE_CODE_INTERNAL: _ClassVar[FailureCode]

class SessionStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SESSION_STATUS_UNSPECIFIED: _ClassVar[SessionStatus]
    SESSION_STATUS_ACTIVE: _ClassVar[SessionStatus]
    SESSION_STATUS_INACTIVE: _ClassVar[SessionStatus]
    SESSION_STATUS_REVOKED: _ClassVar[SessionStatus]

class ActivitySource(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ACTIVITY_SOURCE_UNSPECIFIED: _ClassVar[ActivitySource]
    ACTIVITY_SOURCE_AUTHORITATIVE: _ClassVar[ActivitySource]
    ACTIVITY_SOURCE_DERIVED: _ClassVar[ActivitySource]

class ActivitySeverity(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ACTIVITY_SEVERITY_UNSPECIFIED: _ClassVar[ActivitySeverity]
    ACTIVITY_SEVERITY_INFO: _ClassVar[ActivitySeverity]
    ACTIVITY_SEVERITY_WARNING: _ClassVar[ActivitySeverity]
    ACTIVITY_SEVERITY_ERROR: _ClassVar[ActivitySeverity]
JOB_STATE_UNSPECIFIED: JobState
JOB_STATE_PENDING: JobState
JOB_STATE_RUNNING: JobState
JOB_STATE_COMPLETED: JobState
JOB_STATE_FAILED: JobState
JOB_STATE_CANCELLED: JobState
TASK_STATE_UNSPECIFIED: TaskState
TASK_STATE_PENDING: TaskState
TASK_STATE_LEASED: TaskState
TASK_STATE_COMPLETED: TaskState
TASK_STATE_FAILED: TaskState
TASK_STATE_CANCELLED: TaskState
ATTEMPT_STATE_UNSPECIFIED: AttemptState
ATTEMPT_STATE_ACTIVE: AttemptState
ATTEMPT_STATE_COMPLETED: AttemptState
ATTEMPT_STATE_FAILED: AttemptState
ATTEMPT_STATE_EXPIRED: AttemptState
ATTEMPT_STATE_REVOKED: AttemptState
FAILURE_CODE_UNSPECIFIED: FailureCode
FAILURE_CODE_INVALID_INPUT: FailureCode
FAILURE_CODE_EXECUTION_ERROR: FailureCode
FAILURE_CODE_DEADLINE_EXCEEDED: FailureCode
FAILURE_CODE_LEASE_EXPIRED: FailureCode
FAILURE_CODE_CANCELLED: FailureCode
FAILURE_CODE_WORKER_LOST: FailureCode
FAILURE_CODE_INTERNAL: FailureCode
SESSION_STATUS_UNSPECIFIED: SessionStatus
SESSION_STATUS_ACTIVE: SessionStatus
SESSION_STATUS_INACTIVE: SessionStatus
SESSION_STATUS_REVOKED: SessionStatus
ACTIVITY_SOURCE_UNSPECIFIED: ActivitySource
ACTIVITY_SOURCE_AUTHORITATIVE: ActivitySource
ACTIVITY_SOURCE_DERIVED: ActivitySource
ACTIVITY_SEVERITY_UNSPECIFIED: ActivitySeverity
ACTIVITY_SEVERITY_INFO: ActivitySeverity
ACTIVITY_SEVERITY_WARNING: ActivitySeverity
ACTIVITY_SEVERITY_ERROR: ActivitySeverity

class CountPrimesParams(_message.Message):
    __slots__ = ("range_start", "range_end")
    RANGE_START_FIELD_NUMBER: _ClassVar[int]
    RANGE_END_FIELD_NUMBER: _ClassVar[int]
    range_start: int
    range_end: int
    def __init__(self, range_start: _Optional[int] = ..., range_end: _Optional[int] = ...) -> None: ...

class CountPrimesResult(_message.Message):
    __slots__ = ("prime_count",)
    PRIME_COUNT_FIELD_NUMBER: _ClassVar[int]
    prime_count: int
    def __init__(self, prime_count: _Optional[int] = ...) -> None: ...

class JobProgress(_message.Message):
    __slots__ = ("total_tasks", "pending_tasks", "leased_tasks", "completed_tasks", "failed_tasks", "cancelled_tasks", "retrying_tasks", "total_attempts")
    TOTAL_TASKS_FIELD_NUMBER: _ClassVar[int]
    PENDING_TASKS_FIELD_NUMBER: _ClassVar[int]
    LEASED_TASKS_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_TASKS_FIELD_NUMBER: _ClassVar[int]
    FAILED_TASKS_FIELD_NUMBER: _ClassVar[int]
    CANCELLED_TASKS_FIELD_NUMBER: _ClassVar[int]
    RETRYING_TASKS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    total_tasks: int
    pending_tasks: int
    leased_tasks: int
    completed_tasks: int
    failed_tasks: int
    cancelled_tasks: int
    retrying_tasks: int
    total_attempts: int
    def __init__(self, total_tasks: _Optional[int] = ..., pending_tasks: _Optional[int] = ..., leased_tasks: _Optional[int] = ..., completed_tasks: _Optional[int] = ..., failed_tasks: _Optional[int] = ..., cancelled_tasks: _Optional[int] = ..., retrying_tasks: _Optional[int] = ..., total_attempts: _Optional[int] = ...) -> None: ...

class TaskResult(_message.Message):
    __slots__ = ("count_primes",)
    COUNT_PRIMES_FIELD_NUMBER: _ClassVar[int]
    count_primes: CountPrimesResult
    def __init__(self, count_primes: _Optional[_Union[CountPrimesResult, _Mapping]] = ...) -> None: ...

class TaskFailure(_message.Message):
    __slots__ = ("code", "message", "retryable")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    code: FailureCode
    message: str
    retryable: bool
    def __init__(self, code: _Optional[_Union[FailureCode, str]] = ..., message: _Optional[str] = ..., retryable: _Optional[bool] = ...) -> None: ...

class JobResult(_message.Message):
    __slots__ = ("count_primes",)
    COUNT_PRIMES_FIELD_NUMBER: _ClassVar[int]
    count_primes: CountPrimesResult
    def __init__(self, count_primes: _Optional[_Union[CountPrimesResult, _Mapping]] = ...) -> None: ...

class JobFailure(_message.Message):
    __slots__ = ("code", "message")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    code: FailureCode
    message: str
    def __init__(self, code: _Optional[_Union[FailureCode, str]] = ..., message: _Optional[str] = ...) -> None: ...
