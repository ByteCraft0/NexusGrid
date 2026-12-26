"""Unit tests for NexusGrid Python SDK."""

from __future__ import annotations

from unittest.mock import MagicMock

import grpc
import pytest

from nexusgrid import (
    AuthenticationError,
    NexusGridClient,
    NotFoundError,
    PermissionDeniedError,
    ValidationError,
)
from nexusgrid.exceptions import map_grpc_error


class _FakeRpcError(grpc.RpcError):
    def __init__(self, code: grpc.StatusCode, details: str) -> None:
        super().__init__()
        self._code = code
        self._details = details

    def code(self) -> grpc.StatusCode:
        return self._code

    def details(self) -> str:
        return self._details


def test_requires_tls_for_remote_controller() -> None:
    with pytest.raises(ValidationError):
        NexusGridClient("10.0.0.5:9090", allow_insecure_loopback=True)
    with pytest.raises(ValidationError):
        NexusGridClient("127.0.0.1:9090", allow_insecure_loopback=False)


def test_submit_validation_rejects_invalid_range() -> None:
    with NexusGridClient("127.0.0.1:9090", allow_insecure_loopback=True) as client:
        with pytest.raises(ValidationError):
            client.submit_count_primes(0, 100, 10)
        with pytest.raises(ValidationError):
            client.submit_count_primes(100, 50, 10)
        with pytest.raises(ValidationError):
            client.submit_count_primes(1, 100, 0)


def test_submit_preserves_request_id_on_retryable_error() -> None:
    with NexusGridClient("127.0.0.1:9090", allow_insecure_loopback=True) as client:
        seen_req_ids: list[str] = []

        def fake_submit(req, timeout=None):
            seen_req_ids.append(req.request_id)
            if len(seen_req_ids) == 1:
                raise _FakeRpcError(grpc.StatusCode.UNAVAILABLE, "transient")
            resp = MagicMock()
            resp.job_id = "job_123"
            return resp

        fake_get = MagicMock()
        fake_get.job_id = "job_123"
        fake_get.request_id = "fixed-req"
        fake_get.workload = "count_primes_v1"
        fake_get.owner_id = "client:alice"
        fake_get.state = 3
        fake_get.chunk_size = 25000
        fake_get.tasks = []
        fake_get.tasks_truncated = False
        fake_get.next_task_offset = 0
        fake_get.HasField.return_value = False

        client._jobs = MagicMock()
        client._jobs.SubmitJob.side_effect = fake_submit
        client._jobs.GetJob.return_value = fake_get

        job = client.submit_count_primes(1, 100000, 25000, request_id="fixed-req", max_retries=1)
        assert job.job_id == "job_123"
        assert seen_req_ids == ["fixed-req", "fixed-req"]


def test_grpc_error_mapping() -> None:
    assert isinstance(map_grpc_error(_FakeRpcError(grpc.StatusCode.UNAUTHENTICATED, "bad cert")), AuthenticationError)
    assert isinstance(map_grpc_error(_FakeRpcError(grpc.StatusCode.PERMISSION_DENIED, "denied")), PermissionDeniedError)
    assert isinstance(map_grpc_error(_FakeRpcError(grpc.StatusCode.NOT_FOUND, "missing")), NotFoundError)
