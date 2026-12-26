# NexusGrid Python SDK (`nexusgrid-sdk`)

Typed Python gRPC client for the NexusGrid distributed execution engine.

## Supported Python Versions

- Python 3.11+ (verified on Python 3.14.7 with `grpcio`, `protobuf`, `build`, and `pytest`).

## Installation (Local Build)

```bash
cd sdk/python
python -m build
pip install dist/nexusgrid_sdk-0.6.0-py3-none-any.whl
```

## Quick Start (mTLS)

```python
from nexusgrid import NexusGridClient, TLSConfig

tls = TLSConfig(
    ca_cert_path="certs/ca.crt",
    client_cert_path="certs/alice.crt",
    client_key_path="certs/alice.key",
    server_name="localhost",
)

with NexusGridClient("127.0.0.1:9090", tls=tls) as client:
    job = client.submit_count_primes(1, 100_000, chunk_size=25_000)
    completed = client.wait_for_job(job.job_id, timeout=30.0)
    print(f"Prime count: {completed.prime_count}")
```
