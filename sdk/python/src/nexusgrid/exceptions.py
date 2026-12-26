"""Typed exceptions for the NexusGrid Python SDK."""

from __future__ import annotations

import grpc


class NexusGridError(Exception):
    """Base exception for all NexusGrid SDK errors."""

    def __init__(self, message: str, code: grpc.StatusCode | None = None) -> None:
        super().__init__(message)
        self.code = code


class ValidationError(NexusGridError):
    """Raised when request arguments or workload parameters are invalid."""


class AuthenticationError(NexusGridError):
    """Raised when mTLS authentication fails or credentials are missing."""


class PermissionDeniedError(NexusGridError):
    """Raised when the authenticated principal lacks permission for an RPC."""


class NotFoundError(NexusGridError):
    """Raised when a job or worker is not found or not owned by the caller."""


class ConflictError(NexusGridError):
    """Raised on conflicting idempotency key reuse or invalid state transitions."""


class TimeoutError(NexusGridError):
    """Raised when an RPC deadline or wait_for_job timeout is exceeded."""


class UnavailableError(NexusGridError):
    """Raised when the controller or its backing store is temporarily unavailable."""


class JobFailedError(NexusGridError):
    """Raised when waiting on a job that terminates in FAILED or CANCELLED state."""


def map_grpc_error(err: grpc.RpcError) -> NexusGridError:
    code = err.code()
    details = err.details() or str(err)
    if code == grpc.StatusCode.INVALID_ARGUMENT:
        return ValidationError(details, code)
    if code == grpc.StatusCode.UNAUTHENTICATED:
        return AuthenticationError(details, code)
    if code == grpc.StatusCode.PERMISSION_DENIED:
        return PermissionDeniedError(details, code)
    if code == grpc.StatusCode.NOT_FOUND:
        return NotFoundError(details, code)
    if code in (grpc.StatusCode.ALREADY_EXISTS, grpc.StatusCode.FAILED_PRECONDITION):
        return ConflictError(details, code)
    if code == grpc.StatusCode.DEADLINE_EXCEEDED:
        return TimeoutError(details, code)
    if code in (grpc.StatusCode.UNAVAILABLE, grpc.StatusCode.RESOURCE_EXHAUSTED):
        return UnavailableError(details, code)
    return NexusGridError(details, code)
