"""Context-managed gRPC client for NexusGrid."""

from __future__ import annotations

import ipaddress
import time
import uuid
from datetime import datetime, timezone
from pathlib import Path
from typing import Iterable

import grpc

from nexusgrid._proto.nexus.v1 import (
    job_service_pb2,
    job_service_pb2_grpc,
    management_service_pb2,
    management_service_pb2_grpc,
    types_pb2,
)
from nexusgrid.exceptions import (
    JobFailedError,
    TimeoutError as NexusTimeoutError,
    UnavailableError,
    ValidationError,
    map_grpc_error,
)
from nexusgrid.models import (
    ActivityEvent,
    AttemptInfo,
    ClusterSummary,
    ControllerInfo,
    JobDetails,
    JobProgress,
    JobSummary,
    ListJobsPage,
    TLSConfig,
    TaskInfo,
    WorkerDetails,
    WorkerSlot,
    WorkerSummary,
)


def _is_loopback_target(target: str) -> bool:
    host = target.rsplit(":", 1)[0].strip("[]")
    if host.lower() == "localhost":
        return True
    try:
        return ipaddress.ip_address(host).is_loopback
    except ValueError:
        return False


def _ts_to_dt(ts) -> datetime | None:
    if ts is None or (ts.seconds == 0 and ts.nanos == 0):
        return None
    return datetime.fromtimestamp(ts.seconds + ts.nanos / 1e9, tz=timezone.utc)


def _job_state_str(s: int) -> str:
    return {
        types_pb2.JOB_STATE_PENDING: "pending",
        types_pb2.JOB_STATE_RUNNING: "running",
        types_pb2.JOB_STATE_COMPLETED: "completed",
        types_pb2.JOB_STATE_FAILED: "failed",
        types_pb2.JOB_STATE_CANCELLED: "cancelled",
    }.get(s, "unspecified")


def _task_state_str(s: int) -> str:
    return {
        types_pb2.TASK_STATE_PENDING: "pending",
        types_pb2.TASK_STATE_LEASED: "leased",
        types_pb2.TASK_STATE_COMPLETED: "completed",
        types_pb2.TASK_STATE_FAILED: "failed",
        types_pb2.TASK_STATE_CANCELLED: "cancelled",
    }.get(s, "unspecified")


def _attempt_state_str(s: int) -> str:
    return {
        types_pb2.ATTEMPT_STATE_ACTIVE: "active",
        types_pb2.ATTEMPT_STATE_COMPLETED: "completed",
        types_pb2.ATTEMPT_STATE_FAILED: "failed",
        types_pb2.ATTEMPT_STATE_EXPIRED: "expired",
        types_pb2.ATTEMPT_STATE_REVOKED: "revoked",
    }.get(s, "unspecified")


def _to_progress(p) -> JobProgress:
    return JobProgress(
        total_tasks=p.total_tasks,
        pending_tasks=p.pending_tasks,
        leased_tasks=p.leased_tasks,
        completed_tasks=p.completed_tasks,
        failed_tasks=p.failed_tasks,
        cancelled_tasks=p.cancelled_tasks,
        retrying_tasks=p.retrying_tasks,
        total_attempts=p.total_attempts,
    )


class NexusGridClient:
    """Synchronous, context-managed client for NexusGrid JobService and ManagementService."""

    def __init__(
        self,
        controller_addr: str,
        *,
        tls: TLSConfig | None = None,
        allow_insecure_loopback: bool = False,
        default_timeout: float = 10.0,
    ) -> None:
        if not controller_addr:
            raise ValidationError("controller_addr is required")
        if default_timeout <= 0:
            raise ValidationError("default_timeout must be positive")

        self._addr = controller_addr
        self._timeout = default_timeout

        if tls is not None:
            ca_bytes = Path(tls.ca_cert_path).read_bytes()
            cert_bytes = Path(tls.client_cert_path).read_bytes()
            key_bytes = Path(tls.client_key_path).read_bytes()
            creds = grpc.ssl_channel_credentials(
                root_certificates=ca_bytes,
                private_key=key_bytes,
                certificate_chain=cert_bytes,
            )
            opts: list[tuple[str, str]] = []
            if tls.server_name:
                opts.append(("grpc.ssl_target_name_override", tls.server_name))
            self._channel = grpc.secure_channel(controller_addr, creds, options=opts)
        else:
            if not allow_insecure_loopback or not _is_loopback_target(controller_addr):
                raise ValidationError(
                    "TLSConfig is required unless allow_insecure_loopback=True on a loopback address"
                )
            self._channel = grpc.insecure_channel(controller_addr)

        self._jobs = job_service_pb2_grpc.JobServiceStub(self._channel)
        self._mgmt = management_service_pb2_grpc.ManagementServiceStub(self._channel)

    def __enter__(self) -> NexusGridClient:
        return self

    def __exit__(self, exc_type, exc, tb) -> None:
        self.close()

    def close(self) -> None:
        self._channel.close()

    def submit_count_primes(
        self,
        range_start: int,
        range_end: int,
        chunk_size: int,
        *,
        request_id: str | None = None,
        max_retries: int = 2,
        timeout: float | None = None,
    ) -> JobDetails:
        """Submit a count_primes_v1 job, preserving request_id across retryable ambiguous failures."""
        if range_start < 1 or range_end < range_start or chunk_size <= 0:
            raise ValidationError("Invalid range_start, range_end, or chunk_size")

        req_id = request_id or f"py-{uuid.uuid4().hex[:16]}"
        req = job_service_pb2.SubmitJobRequest(
            request_id=req_id,
            workload="count_primes_v1",
            chunk_size=chunk_size,
            count_primes=types_pb2.CountPrimesParams(
                range_start=range_start,
                range_end=range_end,
            ),
        )
        deadline = timeout or self._timeout
        last_err: Exception | None = None
        for attempt in range(max_retries + 1):
            try:
                resp = self._jobs.SubmitJob(req, timeout=deadline)
                return self.get_job(resp.job_id, timeout=deadline)
            except grpc.RpcError as err:
                mapped = map_grpc_error(err)
                last_err = mapped
                if err.code() in (grpc.StatusCode.UNAVAILABLE, grpc.StatusCode.DEADLINE_EXCEEDED) and attempt < max_retries:
                    time.sleep(0.25 * (attempt + 1))
                    continue
                raise mapped from err
        assert last_err is not None
        raise last_err

    def get_job(
        self,
        job_id: str,
        *,
        task_offset: int = 0,
        max_tasks: int = 100,
        summary_only: bool = False,
        timeout: float | None = None,
    ) -> JobDetails:
        if not job_id:
            raise ValidationError("job_id is required")
        try:
            resp = self._jobs.GetJob(
                job_service_pb2.GetJobRequest(
                    job_id=job_id,
                    summary_only=summary_only,
                    task_offset=task_offset,
                    max_tasks=max_tasks,
                ),
                timeout=timeout or self._timeout,
            )
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

        tasks: list[TaskInfo] = []
        for t in resp.tasks:
            atts = tuple(
                AttemptInfo(
                    attempt_id=a.attempt_id,
                    attempt_number=a.attempt_number,
                    worker_id=a.worker_id,
                    session_id=a.session_id,
                    slot_id=a.slot_id,
                    principal_id=a.principal_id,
                    state=_attempt_state_str(a.state),
                    created_at=_ts_to_dt(a.created_at),
                    completed_at=_ts_to_dt(a.completed_at),
                    prime_count=a.result.count_primes.prime_count if a.HasField("result") and a.result.HasField("count_primes") else None,
                    failure_code=types_pb2.FailureCode.Name(a.failure.code) if a.HasField("failure") else None,
                    failure_message=a.failure.message if a.HasField("failure") else None,
                )
                for a in t.attempts
            )
            tasks.append(
                TaskInfo(
                    task_id=t.task_id,
                    state=_task_state_str(t.state),
                    attempt_count=t.attempt_count,
                    current_attempt_id=t.current_attempt_id,
                    worker_id=t.worker_id,
                    session_id=t.session_id,
                    range_start=t.count_primes_params.range_start if t.HasField("count_primes_params") else None,
                    range_end=t.count_primes_params.range_end if t.HasField("count_primes_params") else None,
                    prime_count=t.count_primes_result.prime_count if t.HasField("count_primes_result") else None,
                    attempts=atts,
                )
            )

        prime_count = None
        if resp.HasField("result") and resp.result.HasField("count_primes"):
            prime_count = resp.result.count_primes.prime_count

        return JobDetails(
            job_id=resp.job_id,
            request_id=resp.request_id,
            workload=resp.workload,
            owner_id=resp.owner_id,
            state=_job_state_str(resp.state),
            progress=_to_progress(resp.progress),
            created_at=_ts_to_dt(resp.created_at),
            updated_at=_ts_to_dt(resp.updated_at),
            completed_at=_ts_to_dt(resp.completed_at),
            chunk_size=resp.chunk_size,
            range_start=resp.count_primes_params.range_start if resp.HasField("count_primes_params") else None,
            range_end=resp.count_primes_params.range_end if resp.HasField("count_primes_params") else None,
            prime_count=prime_count,
            failure_code=types_pb2.FailureCode.Name(resp.failure.code) if resp.HasField("failure") else None,
            failure_message=resp.failure.message if resp.HasField("failure") else None,
            tasks=tuple(tasks),
            tasks_truncated=resp.tasks_truncated,
            next_task_offset=resp.next_task_offset,
        )

    def list_jobs(
        self,
        *,
        search: str = "",
        state: str = "",
        page_size: int = 20,
        offset: int = 0,
        timeout: float | None = None,
    ) -> ListJobsPage:
        state_map = {
            "": types_pb2.JOB_STATE_UNSPECIFIED,
            "pending": types_pb2.JOB_STATE_PENDING,
            "running": types_pb2.JOB_STATE_RUNNING,
            "completed": types_pb2.JOB_STATE_COMPLETED,
            "failed": types_pb2.JOB_STATE_FAILED,
            "cancelled": types_pb2.JOB_STATE_CANCELLED,
        }
        if state.lower() not in state_map:
            raise ValidationError(f"Unsupported job state filter: {state!r}")

        try:
            resp = self._jobs.ListJobs(
                job_service_pb2.ListJobsRequest(
                    search=search,
                    state_filter=state_map[state.lower()],
                    page_size=page_size,
                    offset=offset,
                ),
                timeout=timeout or self._timeout,
            )
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

        jobs = tuple(
            JobSummary(
                job_id=j.job_id,
                request_id=j.request_id,
                workload=j.workload,
                state=_job_state_str(j.state),
                progress=_to_progress(j.progress),
                created_at=_ts_to_dt(j.created_at),
                completed_at=_ts_to_dt(j.completed_at),
                chunk_size=j.chunk_size,
                range_start=j.count_primes_params.range_start if j.HasField("count_primes_params") else None,
                range_end=j.count_primes_params.range_end if j.HasField("count_primes_params") else None,
                prime_count=j.result.count_primes.prime_count if j.HasField("result") and j.result.HasField("count_primes") else None,
            )
            for j in resp.jobs
        )
        return ListJobsPage(
            jobs=jobs,
            total_count=resp.total_count,
            next_offset=resp.next_offset,
            has_more=resp.has_more,
        )

    def cancel_job(
        self,
        job_id: str,
        *,
        reason: str = "Cancelled via Python SDK",
        timeout: float | None = None,
    ) -> str:
        if not job_id:
            raise ValidationError("job_id is required")
        try:
            resp = self._jobs.CancelJob(
                job_service_pb2.CancelJobRequest(job_id=job_id, reason=reason),
                timeout=timeout or self._timeout,
            )
            return _job_state_str(resp.state)
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

    def wait_for_job(
        self,
        job_id: str,
        *,
        timeout: float = 60.0,
        poll_interval: float = 0.25,
        raise_on_failure: bool = True,
    ) -> JobDetails:
        deadline = time.monotonic() + timeout
        while True:
            job = self.get_job(job_id, summary_only=True)
            if job.state in ("completed", "failed", "cancelled"):
                full = self.get_job(job_id, summary_only=False)
                if raise_on_failure and full.state != "completed":
                    raise JobFailedError(
                        f"Job {job_id} ended in state {full.state}: {full.failure_message or ''}"
                    )
                return full
            if time.monotonic() >= deadline:
                raise NexusTimeoutError(f"Timed out waiting for job {job_id} after {timeout}s")
            time.sleep(min(poll_interval, max(0.05, deadline - time.monotonic())))

    def get_controller_info(self, *, timeout: float | None = None) -> ControllerInfo:
        try:
            resp = self._mgmt.GetControllerInfo(
                management_service_pb2.GetControllerInfoRequest(),
                timeout=timeout or self._timeout,
            )
            return ControllerInfo(
                available=resp.available,
                build_version=resp.build_version,
                protocol_version=resp.protocol_version,
                store_backend=resp.store_backend,
                schema_version=resp.schema_version,
                security_mode=resp.security_mode,
                negotiated_tls_version=resp.negotiated_tls_version,
                caller_principal=resp.caller_principal,
                caller_role=resp.caller_role,
                caller_uri=resp.caller_uri,
                authorized_scopes=tuple(resp.authorized_scopes),
                authority_epoch=resp.authority_epoch,
            )
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

    def get_cluster_summary(self, *, timeout: float | None = None) -> ClusterSummary:
        try:
            resp = self._mgmt.GetClusterSummary(
                management_service_pb2.GetClusterSummaryRequest(),
                timeout=timeout or self._timeout,
            )
            return ClusterSummary(
                total_workers=resp.total_workers,
                active_workers=resp.active_workers,
                idle_workers=resp.idle_workers,
                busy_workers=resp.busy_workers,
                expired_workers=resp.expired_workers,
                unavailable_workers=resp.unavailable_workers,
                total_slots=resp.total_slots,
                occupied_slots=resp.occupied_slots,
                available_slots=resp.available_slots,
                store_backend=resp.store_backend,
                schema_version=resp.schema_version,
                authority_epoch=resp.authority_epoch,
            )
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

    def list_workers(
        self,
        *,
        search: str = "",
        activity: str = "",
        page_size: int = 50,
        offset: int = 0,
        timeout: float | None = None,
    ) -> tuple[WorkerSummary, ...]:
        try:
            resp = self._mgmt.ListWorkers(
                management_service_pb2.ListWorkersRequest(
                    search=search,
                    activity_filter=activity,
                    page_size=page_size,
                    offset=offset,
                ),
                timeout=timeout or self._timeout,
            )
            return tuple(self._to_worker_summary(w) for w in resp.workers)
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

    def get_worker(
        self,
        worker_id: str,
        *,
        principal_id: str = "",
        timeout: float | None = None,
    ) -> WorkerDetails:
        try:
            resp = self._mgmt.GetWorker(
                management_service_pb2.GetWorkerRequest(
                    worker_id=worker_id,
                    principal_id=principal_id,
                ),
                timeout=timeout or self._timeout,
            )
            slots = tuple(
                WorkerSlot(
                    slot_id=s.slot_id,
                    task_id=s.task_id,
                    job_id=s.job_id,
                    attempt_id=s.attempt_id,
                    lease_expires_at=_ts_to_dt(s.lease_expires_at),
                )
                for s in resp.slots
            )
            return WorkerDetails(worker=self._to_worker_summary(resp.worker), slots=slots)
        except grpc.RpcError as err:
            raise map_grpc_error(err) from err

    @staticmethod
    def _to_worker_summary(w) -> WorkerSummary:
        status_str = {
            types_pb2.SESSION_STATUS_ACTIVE: "active",
            types_pb2.SESSION_STATUS_INACTIVE: "inactive",
            types_pb2.SESSION_STATUS_REVOKED: "revoked",
        }.get(w.status, "unspecified")
        return WorkerSummary(
            worker_id=w.worker_id,
            principal_id=w.principal_id,
            principal_uri=w.principal_uri,
            session_id=w.session_id,
            status=status_str,
            activity_state=w.activity_state,
            total_slots=w.total_slots,
            occupied_slots=w.occupied_slots,
            available_slots=w.available_slots,
            supported_workloads=tuple(w.supported_workloads),
            registered_at=_ts_to_dt(w.registered_at),
            last_heartbeat_at=_ts_to_dt(w.last_heartbeat_at),
            active_job_ids=tuple(w.active_job_ids),
        )
