# Development Setup and Verification

## Prerequisites

- Go `1.27.5` (matching `go.mod`)
- Protocol Buffers compiler `protoc` (`36.2`)
- `protoc-gen-go` `v1.36.6`
- `protoc-gen-go-grpc` `v1.5.1`

Ensure Go's binary directory (`$(go env GOPATH)/bin` or `$(go env GOBIN)`) is on `PATH`.

## Code Generation

Regenerate Go Protobuf and gRPC bindings from the repository root:

Windows PowerShell:

```powershell
.\scripts\gen-proto.ps1
```

Linux / macOS / CI (bash):

```bash
bash scripts/gen-proto.sh
```

## Local Verification Commands

```powershell
go fmt ./...
go mod verify
go vet ./...
go test -p 1 -count=1 -v ./...
go test -p 1 -cover ./...
go build ./...
```

> **Note on PostgreSQL test execution (`-p 1`):** Both `internal/store/postgres` and `tests/integration` use isolated PostgreSQL schemas within `NEXUSGRID_TEST_DATABASE_URL`, but PostgreSQL advisory locks (`pg_try_advisory_lock` on `controllerAuthorityLockKey`) are database-wide. Always pass `-p 1` so packages execute sequentially against the shared test database without contending on controller authority locks.

## Windows PowerShell Manual Acceptance Procedure (Phase 03)

1. Open four PowerShell terminals in `Source/`.
2. Terminal 1 — start the controller (loopback-only):
   ```powershell
   go run ./cmd/controller --listen 127.0.0.1:9090
   ```
3. Terminal 2 — start `worker-a`:
   ```powershell
   go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-a --slots 1
   ```
4. Terminal 3 — start `worker-b`:
   ```powershell
   go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-b --slots 1
   ```
5. Terminal 4 — submit a bounded workload large enough to observe mid-flight worker termination (`1..25000000`, `chunk-size=2500000`):
   ```powershell
   go run ./cmd/nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 25000000 --chunk-size 2500000
   ```
6. Inspect the running job to confirm both workers hold active leases, then terminate Terminal 3 (`worker-b`, e.g. `Ctrl+C` or `Stop-Process -Force`):
   ```powershell
   go run ./cmd/nexus get --controller 127.0.0.1:9090 --job-id <job-id>
   ```
7. Wait for `worker-a` and the controller to recover the lost task and complete the job:
   ```powershell
   go run ./cmd/nexus get --controller 127.0.0.1:9090 --job-id <job-id> --wait --wait-timeout 90s
   ```
   Expected final output: `State: JOB_STATE_COMPLETED`, `attempts=11` (showing the lost task was retried once), and `Final Aggregated Result: 1565927`.
8. For the standard `1..100000` acceptance check:
   ```powershell
   go run ./cmd/nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000 --wait
   ```
   Expected final output: `Final Aggregated Result: 9592`.
9. Press `Ctrl+C` in each surviving worker and controller terminal to verify graceful shutdown.

## Current Phase 04 Limitations & Security Boundaries

- **Trusted localhost only**: Plaintext gRPC and PostgreSQL connections are restricted to loopback addresses (`127.0.0.1` / `::1` / `localhost`).
- **Single-controller authority**: Exactly one active controller per PostgreSQL database is enforced via a session-level PostgreSQL advisory lock plus a durable fencing `epoch` in `controller_authority`. Active-active scheduling and automatic failover are Phase 05+ scope.
- **No production auth/TLS**: No mTLS, remote worker authentication, Kubernetes, or web UI is included.

## Phase 04: PostgreSQL Persistence Setup & Workflow

### 1. Start PostgreSQL via Docker Compose

The repository includes `compose.yaml` (PostgreSQL 17, localhost-only `127.0.0.1:5432`, persistent volume `nexusgrid-postgres-data`).

```powershell
# Start database (do NOT use 'docker compose down -v' against development data)
docker compose up -d
```

### 2. Local Environment Configuration

Copy `.env.example` to `.env.nexusgrid` (gitignored; never commit or print its values).

- `NEXUSGRID_DATABASE_URL`: Development database (`nexusgrid`) using non-superuser role `nexusgrid_app`.
- `NEXUSGRID_TEST_DATABASE_URL`: Isolated integration test database (`nexusgrid_test`). Integration tests create and drop isolated schemas inside `nexusgrid_test` and refuse to run against `nexusgrid`.

Load `.env.nexusgrid` safely in PowerShell without displaying secret values:

```powershell
Get-Content .env.nexusgrid | ForEach-Object {
    if ($_ -match '^\s*([^#][^=]+)=(.*)$') {
        [Environment]::SetEnvironmentVariable($matches[1].Trim(), $matches[2].Trim(), 'Process')
    }
}
```

### 3. Migrations and Backend Selection

```powershell
# Apply pending migrations to NEXUSGRID_DATABASE_URL
go run ./cmd/migrate

# Verify schema compatibility without modifying data
go run ./cmd/migrate --check

# Start controller with MemoryStore (default)
go run ./cmd/controller --listen 127.0.0.1:9090 --store memory

# Start controller with PostgresStore (reads NEXUSGRID_DATABASE_URL)
go run ./cmd/controller --listen 127.0.0.1:9090 --store postgres
```

### 4. Windows PowerShell Manual Acceptance Procedure (Phase 04)

1. Load `.env.nexusgrid` into your PowerShell session using the silent loader above and run `go run ./cmd/migrate`.
2. Terminal 1 — start controller in PostgreSQL mode:
   `go run ./cmd/controller --listen 127.0.0.1:9090 --store postgres`
3. Terminal 2 — start a worker:
   `go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-pg-1 --slots 2`
4. Terminal 3 — submit the 25M prime-counting job:
   `go run ./cmd/nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 25000000 --chunk-size 1000000`
5. Poll `go run ./cmd/nexus get --controller 127.0.0.1:9090 --job-id <job-id>` until `completed >= 1` and `leased >= 1`, then terminate Terminal 1 (`Ctrl+C` or `Stop-Process -Force`).
6. Restart Terminal 1 (`go run ./cmd/controller --listen 127.0.0.1:9090 --store postgres`) and wait in Terminal 3:
   `go run ./cmd/nexus get --controller 127.0.0.1:9090 --job-id <job-id> --wait`
7. Verify `State: JOB_STATE_COMPLETED`, `Final Aggregated Result: 1565927`, and that previously completed tasks were not re-executed.
8. Verify Docker volume durability: `docker stop nexusgrid-postgres`, `docker start nexusgrid-postgres`, restart controller, and run `go run ./cmd/nexus get --controller 127.0.0.1:9090 --job-id <job-id>` to confirm the completed job and result persist.


## Phase 05: Multi-Machine & Certificate Tooling

- Provision development certificates via `go run ./cmd/nexus cert ...` or `scripts/gen-certs.ps1` / `scripts/gen-certs.sh`.
- See [Multi-Machine Setup Guide](multi-machine-setup.md) and [Security Architecture](security.md) for TLS configuration, PostgreSQL migration `0003`, and LAN deployment steps.


## Phase 06 Development Commands

- **Frontend (`web/`)**:
  ```powershell
  cd web
  npm install
  npm run typecheck
  npm run lint
  npm test
  npm run build
  ```
- **Gateway (`cmd/gateway`)**:
  ```powershell
  go run ./cmd/gateway --listen 127.0.0.1:8080 --controller 127.0.0.1:9090 --security-mode loopback --static-dir web/dist
  ```
- **Python SDK (`sdk/python/`)**:
  ```powershell
  .\scripts\gen-proto-python.ps1
  cd sdk\python
  python -m pytest -v
  python -m build
  ```
