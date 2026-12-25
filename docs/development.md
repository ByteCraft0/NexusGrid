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

## Windows PowerShell Manual Acceptance Procedure (Phase 02)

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
5. Terminal 4 — submit the `count_primes_v1` acceptance job (`1..100000`, `chunk-size=25000`):
   ```powershell
   go run ./cmd/nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000 --wait
   ```
   Expected final output: `Final Aggregated Result: 9592`.
6. Inspect or cancel a job:
   ```powershell
   go run ./cmd/nexus get --controller 127.0.0.1:9090 --job-id <job-id>
   go run ./cmd/nexus cancel --controller 127.0.0.1:9090 --job-id <job-id>
   ```
7. Press `Ctrl+C` in each worker and controller terminal to verify graceful shutdown.

## Current Phase 02 Limitations & Security Boundaries

- **Trusted localhost only**: Plaintext gRPC is restricted to loopback addresses (`127.0.0.1` / `::1` / `localhost`). Any local process able to connect to the controller is inside the current trust boundary.
- **No Phase 03 fault recovery**: Expired leases or worker failures transition the task and job to a safe `failed` state rather than automatically redistributing or retrying tasks.
- **Volatile storage**: `MemoryStore` is in-memory only; controller restarts lose all state.
- **No production auth/TLS**: No mTLS, remote worker authentication, PostgreSQL persistence, Docker/Kubernetes, or web UI is included.
