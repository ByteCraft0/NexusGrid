# NexusGrid Production Deployment Guide

## Deployment Profiles

NexusGrid distinguishes between two explicit deployment profiles on the controller (`--profile` / `NEXUSGRID_PROFILE`):

- **`development`** (default):
  - Permits `memory` or `postgres` store backends.
  - Permits `loopback` (plaintext on `127.0.0.1` / `::1` / `localhost` only) or `mtls` security modes.
- **`production`**:
  - Requires `--store postgres` (`NEXUSGRID_STORE_BACKEND=postgres`).
  - Requires explicit `--security-mode mtls` (`NEXUSGRID_SECURITY_MODE=mtls`).
  - Requires complete mTLS credentials (`--tls-ca`, `--tls-cert`, `--tls-key`).
  - Fails closed on any missing or incompatible configuration; there is no implicit fallback to `memory` or `loopback`.

## Containerized Production Stack (`compose.prod.yaml`)

NexusGrid provides a multi-stage `Dockerfile` (targets: `migrate`, `controller`, `worker`, `gateway`) and a dedicated `compose.prod.yaml` that preserves the development `compose.yaml` workflow.

### Security & Runtime Hardening
- All NexusGrid containers run as non-root UID/GID `65532:65532` on minimal `alpine:3.21` images.
- Root filesystems are mounted `read_only: true` with `cap_drop: [ALL]` and `no-new-privileges:true`.
- Certificates are mounted read-only (`/run/nexusgrid/certs:ro`) and never baked into images.
- Each worker uses its own distinct `worker-<id>.crt` and `worker-<id>.key` matching its `--id` and URI SAN `nexusgrid://worker/<id>`.

### Certificate Provisioning

Generate a private CA and per-entity certificates (stored outside Git, never committed):

```powershell
nexus cert init-ca --out-dir .\certs
nexus cert issue-controller --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --dns "localhost,controller" --ip "127.0.0.1"
nexus cert issue-worker --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --id worker-1
nexus cert issue-worker --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --id worker-2
nexus cert issue-client --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --id alice
nexus cert issue-observer --ca-cert .\certs\ca.crt --ca-key .\certs\ca.key --out-dir .\certs --id ops
```

### Launching the Stack

```powershell
$env:NEXUSGRID_POSTGRES_ADMIN_PASSWORD = "<strong-admin-password>"
$env:NEXUSGRID_DATABASE_URL = "postgres://postgres:<strong-admin-password>@postgres:5432/nexusgrid?sslmode=disable"
$env:NEXUSGRID_CERTS_DIR = ".\certs"
docker compose -f compose.prod.yaml up -d --wait
```

### Gateway & Dashboard Security Model

The HTTP gateway (`cmd/gateway`) enforces loopback-only binding (`127.0.0.1` / `localhost` / `::1`), Host/Origin validation, one-time bootstrap token exchange, `HttpOnly` session cookies, and CSRF protection. For remote administration, access the gateway over an SSH tunnel (`ssh -L 8080:127.0.0.1:8080 <host>`) or a dedicated authenticating reverse proxy rather than disabling gateway loopback/origin protections.
