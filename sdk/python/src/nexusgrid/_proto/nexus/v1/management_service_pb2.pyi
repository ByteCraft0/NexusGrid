import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from nexusgrid._proto.nexus.v1 import job_service_pb2 as _job_service_pb2
from nexusgrid._proto.nexus.v1 import types_pb2 as _types_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetControllerInfoRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetControllerInfoResponse(_message.Message):
    __slots__ = ("available", "build_version", "protocol_version", "store_backend", "schema_version", "security_mode", "negotiated_tls_version", "caller_principal", "caller_role", "caller_uri", "authorized_scopes", "server_time", "authority_epoch", "cert_not_before", "cert_not_after")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    BUILD_VERSION_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    STORE_BACKEND_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    SECURITY_MODE_FIELD_NUMBER: _ClassVar[int]
    NEGOTIATED_TLS_VERSION_FIELD_NUMBER: _ClassVar[int]
    CALLER_PRINCIPAL_FIELD_NUMBER: _ClassVar[int]
    CALLER_ROLE_FIELD_NUMBER: _ClassVar[int]
    CALLER_URI_FIELD_NUMBER: _ClassVar[int]
    AUTHORIZED_SCOPES_FIELD_NUMBER: _ClassVar[int]
    SERVER_TIME_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_EPOCH_FIELD_NUMBER: _ClassVar[int]
    CERT_NOT_BEFORE_FIELD_NUMBER: _ClassVar[int]
    CERT_NOT_AFTER_FIELD_NUMBER: _ClassVar[int]
    available: bool
    build_version: str
    protocol_version: str
    store_backend: str
    schema_version: int
    security_mode: str
    negotiated_tls_version: str
    caller_principal: str
    caller_role: str
    caller_uri: str
    authorized_scopes: _containers.RepeatedScalarFieldContainer[str]
    server_time: _timestamp_pb2.Timestamp
    authority_epoch: int
    cert_not_before: str
    cert_not_after: str
    def __init__(self, available: _Optional[bool] = ..., build_version: _Optional[str] = ..., protocol_version: _Optional[str] = ..., store_backend: _Optional[str] = ..., schema_version: _Optional[int] = ..., security_mode: _Optional[str] = ..., negotiated_tls_version: _Optional[str] = ..., caller_principal: _Optional[str] = ..., caller_role: _Optional[str] = ..., caller_uri: _Optional[str] = ..., authorized_scopes: _Optional[_Iterable[str]] = ..., server_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., authority_epoch: _Optional[int] = ..., cert_not_before: _Optional[str] = ..., cert_not_after: _Optional[str] = ...) -> None: ...

class GetClusterSummaryRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetClusterSummaryResponse(_message.Message):
    __slots__ = ("total_workers", "active_workers", "idle_workers", "busy_workers", "expired_workers", "unavailable_workers", "total_slots", "occupied_slots", "available_slots", "store_backend", "schema_version", "authority_epoch", "server_time")
    TOTAL_WORKERS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_WORKERS_FIELD_NUMBER: _ClassVar[int]
    IDLE_WORKERS_FIELD_NUMBER: _ClassVar[int]
    BUSY_WORKERS_FIELD_NUMBER: _ClassVar[int]
    EXPIRED_WORKERS_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_WORKERS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_SLOTS_FIELD_NUMBER: _ClassVar[int]
    OCCUPIED_SLOTS_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_SLOTS_FIELD_NUMBER: _ClassVar[int]
    STORE_BACKEND_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_EPOCH_FIELD_NUMBER: _ClassVar[int]
    SERVER_TIME_FIELD_NUMBER: _ClassVar[int]
    total_workers: int
    active_workers: int
    idle_workers: int
    busy_workers: int
    expired_workers: int
    unavailable_workers: int
    total_slots: int
    occupied_slots: int
    available_slots: int
    store_backend: str
    schema_version: int
    authority_epoch: int
    server_time: _timestamp_pb2.Timestamp
    def __init__(self, total_workers: _Optional[int] = ..., active_workers: _Optional[int] = ..., idle_workers: _Optional[int] = ..., busy_workers: _Optional[int] = ..., expired_workers: _Optional[int] = ..., unavailable_workers: _Optional[int] = ..., total_slots: _Optional[int] = ..., occupied_slots: _Optional[int] = ..., available_slots: _Optional[int] = ..., store_backend: _Optional[str] = ..., schema_version: _Optional[int] = ..., authority_epoch: _Optional[int] = ..., server_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class WorkerSlotSummary(_message.Message):
    __slots__ = ("slot_id", "task_id", "job_id", "attempt_id", "lease_expires_at")
    SLOT_ID_FIELD_NUMBER: _ClassVar[int]
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    slot_id: str
    task_id: str
    job_id: str
    attempt_id: str
    lease_expires_at: _timestamp_pb2.Timestamp
    def __init__(self, slot_id: _Optional[str] = ..., task_id: _Optional[str] = ..., job_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., lease_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class WorkerSummary(_message.Message):
    __slots__ = ("worker_id", "principal_id", "principal_uri", "session_id", "status", "activity_state", "total_slots", "occupied_slots", "available_slots", "supported_workloads", "registered_at", "last_heartbeat_at", "active_job_ids")
    WORKER_ID_FIELD_NUMBER: _ClassVar[int]
    PRINCIPAL_ID_FIELD_NUMBER: _ClassVar[int]
    PRINCIPAL_URI_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_STATE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_SLOTS_FIELD_NUMBER: _ClassVar[int]
    OCCUPIED_SLOTS_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_SLOTS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_WORKLOADS_FIELD_NUMBER: _ClassVar[int]
    REGISTERED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_HEARTBEAT_AT_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_JOB_IDS_FIELD_NUMBER: _ClassVar[int]
    worker_id: str
    principal_id: str
    principal_uri: str
    session_id: str
    status: _types_pb2.SessionStatus
    activity_state: str
    total_slots: int
    occupied_slots: int
    available_slots: int
    supported_workloads: _containers.RepeatedScalarFieldContainer[str]
    registered_at: _timestamp_pb2.Timestamp
    last_heartbeat_at: _timestamp_pb2.Timestamp
    active_job_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, worker_id: _Optional[str] = ..., principal_id: _Optional[str] = ..., principal_uri: _Optional[str] = ..., session_id: _Optional[str] = ..., status: _Optional[_Union[_types_pb2.SessionStatus, str]] = ..., activity_state: _Optional[str] = ..., total_slots: _Optional[int] = ..., occupied_slots: _Optional[int] = ..., available_slots: _Optional[int] = ..., supported_workloads: _Optional[_Iterable[str]] = ..., registered_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_heartbeat_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., active_job_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ListWorkersRequest(_message.Message):
    __slots__ = ("search", "status_filter", "activity_filter", "page_size", "offset")
    SEARCH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FILTER_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_FILTER_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    search: str
    status_filter: _types_pb2.SessionStatus
    activity_filter: str
    page_size: int
    offset: int
    def __init__(self, search: _Optional[str] = ..., status_filter: _Optional[_Union[_types_pb2.SessionStatus, str]] = ..., activity_filter: _Optional[str] = ..., page_size: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListWorkersResponse(_message.Message):
    __slots__ = ("workers", "total_count", "next_offset", "has_more")
    WORKERS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    NEXT_OFFSET_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    workers: _containers.RepeatedCompositeFieldContainer[WorkerSummary]
    total_count: int
    next_offset: int
    has_more: bool
    def __init__(self, workers: _Optional[_Iterable[_Union[WorkerSummary, _Mapping]]] = ..., total_count: _Optional[int] = ..., next_offset: _Optional[int] = ..., has_more: _Optional[bool] = ...) -> None: ...

class GetWorkerRequest(_message.Message):
    __slots__ = ("worker_id", "principal_id")
    WORKER_ID_FIELD_NUMBER: _ClassVar[int]
    PRINCIPAL_ID_FIELD_NUMBER: _ClassVar[int]
    worker_id: str
    principal_id: str
    def __init__(self, worker_id: _Optional[str] = ..., principal_id: _Optional[str] = ...) -> None: ...

class GetWorkerResponse(_message.Message):
    __slots__ = ("worker", "slots")
    WORKER_FIELD_NUMBER: _ClassVar[int]
    SLOTS_FIELD_NUMBER: _ClassVar[int]
    worker: WorkerSummary
    slots: _containers.RepeatedCompositeFieldContainer[WorkerSlotSummary]
    def __init__(self, worker: _Optional[_Union[WorkerSummary, _Mapping]] = ..., slots: _Optional[_Iterable[_Union[WorkerSlotSummary, _Mapping]]] = ...) -> None: ...

class ListClusterActivityRequest(_message.Message):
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

class ListClusterActivityResponse(_message.Message):
    __slots__ = ("events", "total_count", "next_offset", "has_more")
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    NEXT_OFFSET_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[_job_service_pb2.ActivityEvent]
    total_count: int
    next_offset: int
    has_more: bool
    def __init__(self, events: _Optional[_Iterable[_Union[_job_service_pb2.ActivityEvent, _Mapping]]] = ..., total_count: _Optional[int] = ..., next_offset: _Optional[int] = ..., has_more: _Optional[bool] = ...) -> None: ...
