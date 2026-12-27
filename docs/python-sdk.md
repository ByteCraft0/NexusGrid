# NexusGrid Python SDK (`nexusgrid-sdk`)

The Python SDK under `sdk/python/` provides a typed, context-managed gRPC client (`nexusgrid.NexusGridClient`) with explicit mutual TLS support.

## Compatibility

- Supported Python versions: Python 3.11+ (verified on Python 3.14.7 with `grpcio 1.86.1`, `protobuf 7.37.1`, `build 1.6.1`, and `pytest 9.2.0`).

## Building and Installing Locally

```bash
cd sdk/python
python -m build
pip install dist/nexusgrid_sdk-1.0.0-py3-none-any.whl
```

## Public API Summary

- `NexusGridClient(controller_addr, *, tls=None, allow_insecure_loopback=False, default_timeout=10.0)`
  - `submit_count_primes(range_start, range_end, chunk_size, *, request_id=None, max_retries=2, timeout=None) -> JobDetails`
  - `get_job(job_id, *, task_offset=0, max_tasks=100, summary_only=False, timeout=None) -> JobDetails`
  - `list_jobs(*, search="", state="", page_size=20, offset=0, timeout=None) -> ListJobsPage`
  - `cancel_job(job_id, *, reason="Cancelled via Python SDK", timeout=None) -> str`
  - `wait_for_job(job_id, *, timeout=60.0, poll_interval=0.25, raise_on_failure=True) -> JobDetails`
  - `get_controller_info(*, timeout=None) -> ControllerInfo`
  - `get_cluster_summary(*, timeout=None) -> ClusterSummary` *(observer role)*
  - `list_workers(*, search="", activity="", page_size=50, offset=0, timeout=None) -> tuple[WorkerSummary, ...]` *(observer role)*
  - `get_worker(worker_id, *, principal_id="", timeout=None) -> WorkerDetails` *(observer role)*

## Regenerating Python Protobuf Bindings

```powershell
.\scripts\gen-proto-python.ps1
```
or on Linux/macOS:
```bash
bash scripts/gen-proto-python.sh
```
