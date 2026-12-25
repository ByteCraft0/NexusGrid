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
go test -count=1 -v ./...
go test -cover ./...
go build ./...
```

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

## Current Phase 03 Limitations & Security Boundaries

- **Trusted localhost only**: Plaintext gRPC is restricted to loopback addresses (`127.0.0.1` / `::1` / `localhost`). Any local process able to connect to the controller is inside the current trust boundary.
- **Volatile storage (worker recovery only)**: `MemoryStore` is in-memory only; worker failures, lease expirations, and transient task failures are recovered automatically, but **controller** process restarts still lose all state (PostgreSQL persistence is Phase 04 scope).
- **No production auth/TLS**: No mTLS, remote worker authentication, PostgreSQL persistence, Docker/Kubernetes, or web UI is included.
