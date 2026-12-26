"""Typed data models for the NexusGrid Python SDK."""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime
from typing import Literal


@dataclass(frozen=True, slots=True)
class TLSConfig:
    """Explicit mutual TLS configuration for NexusGrid controller connections."""

    ca_cert_path: str
    client_cert_path: str
    client_key_path: str
    server_name: str | None = None


@dataclass(frozen=True, slots=True)
class JobProgress:
    total_tasks: int
    pending_tasks: int
    leased_tasks: int
    completed_tasks: int
    failed_tasks: int
    cancelled_tasks: int
    retrying_tasks: int
    total_attempts: int


@dataclass(frozen=True, slots=True)
class AttemptInfo:
    attempt_id: str
    attempt_number: int
    worker_id: str
    session_id: str
    slot_id: str
    principal_id: str
    state: str
    created_at: datetime | None
    completed_at: datetime | None
    prime_count: int | None = None
    failure_code: str | None = None
    failure_message: str | None = None


@dataclass(frozen=True, slots=True)
class TaskInfo:
    task_id: str
    state: str
    attempt_count: int
    current_attempt_id: str
    worker_id: str
    session_id: str
    range_start: int | None = None
    range_end: int | None = None
    prime_count: int | None = None
    attempts: tuple[AttemptInfo, ...] = ()


@dataclass(frozen=True, slots=True)
class JobSummary:
    job_id: str
    request_id: str
    workload: str
    state: str
    progress: JobProgress
    created_at: datetime | None
    completed_at: datetime | None
    chunk_size: int = 0
    range_start: int | None = None
    range_end: int | None = None
    prime_count: int | None = None


@dataclass(frozen=True, slots=True)
class JobDetails:
    job_id: str
    request_id: str
    workload: str
    owner_id: str
    state: str
    progress: JobProgress
    created_at: datetime | None
    updated_at: datetime | None
    completed_at: datetime | None
    chunk_size: int = 0
    range_start: int | None = None
    range_end: int | None = None
    prime_count: int | None = None
    failure_code: str | None = None
    failure_message: str | None = None
    tasks: tuple[TaskInfo, ...] = ()
    tasks_truncated: bool = False
    next_task_offset: int = 0


@dataclass(frozen=True, slots=True)
class ListJobsPage:
    jobs: tuple[JobSummary, ...]
    total_count: int
    next_offset: int
    has_more: bool


@dataclass(frozen=True, slots=True)
class ControllerInfo:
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
    authorized_scopes: tuple[str, ...] = ()
    authority_epoch: int = 0


@dataclass(frozen=True, slots=True)
class ClusterSummary:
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


@dataclass(frozen=True, slots=True)
class WorkerSummary:
    worker_id: str
    principal_id: str
    principal_uri: str
    session_id: str
    status: str
    activity_state: str
    total_slots: int
    occupied_slots: int
    available_slots: int
    supported_workloads: tuple[str, ...] = ()
    registered_at: datetime | None = None
    last_heartbeat_at: datetime | None = None
    active_job_ids: tuple[str, ...] = ()


@dataclass(frozen=True, slots=True)
class WorkerSlot:
    slot_id: str
    task_id: str
    job_id: str
    attempt_id: str
    lease_expires_at: datetime | None = None


@dataclass(frozen=True, slots=True)
class WorkerDetails:
    worker: WorkerSummary
    slots: tuple[WorkerSlot, ...] = ()


@dataclass(frozen=True, slots=True)
class ActivityEvent:
    event_id: str
    event_type: str
    severity: Literal["info", "warning", "error"]
    source: Literal["authoritative", "derived"]
    timestamp: datetime | None
    job_id: str
    task_id: str
    attempt_id: str
    worker_id: str
    session_id: str
    summary: str
    detail: str = ""
