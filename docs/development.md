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

Both scripts locate Go's bin directory dynamically, validate tool availability, and emit source-relative `*.pb.go` and `*_grpc.pb.go` files under `api/nexus/v1/`.

## Local Verification Commands

```powershell
go fmt ./...
go mod verify
go vet ./...
go test -count=1 -v ./...
go test -cover ./...
go build ./...
```

## Current Phase 00 Limitations

- No gRPC server listeners or client connections are started.
- No job scheduler, task queue, retry loop, or lease reaper is implemented.
- No worker execution runtime or `count_primes_v1` prime-counting implementation exists yet.
- No PostgreSQL persistence, Docker setup, or web UI is included.
