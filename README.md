# NexusGrid

NexusGrid is an open-source distributed computing engine designed for parallel workload execution, pull-based task scheduling, worker coordination, fault tolerance, and system observability.

## Development Status

NexusGrid has implemented **Phase 02 (Worker Management and Scheduling)** on top of the Phase 01 local execution engine:

- Versioned Protobuf and gRPC communication contracts (`api/nexus/v1/`)
- Reproducible Protobuf code generation tooling (`scripts/`)
- Centralized loopback-only gRPC controller (`cmd/controller`, `internal/controller`)
- Concurrency-safe worker registry, session heartbeats, and pull-based task scheduler
- Atomic in-memory state store (`internal/store`) with lease and deadline enforcement
- Concurrent worker runtime (`cmd/worker`, `internal/worker`) with multi-slot execution and explicit lease renewal
- Network-enabled `nexus` CLI (`submit`, `get`, `cancel`) alongside `run-local` (`cmd/nexus`)

Phase 03 automatic task redistribution, retry backoff, persistent PostgreSQL storage, TLS/authentication, and remote untrusted workers are not yet implemented.

## Documentation

- [Architecture](docs/architecture.md)
- [Communication Protocol](docs/protocol.md)
- [Development Setup](docs/development.md)

## Quick Start (Trusted Localhost)

Start the controller, two independent workers, and submit a distributed prime-counting job:

```powershell
# Terminal 1: Controller
go run ./cmd/controller --listen 127.0.0.1:9090

# Terminal 2: Worker A
go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-a --slots 1

# Terminal 3: Worker B
go run ./cmd/worker --controller 127.0.0.1:9090 --id worker-b --slots 1

# Terminal 4: Submit and wait
go run ./cmd/nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000 --wait
```

Local-only execution remains available independently:

```powershell
go run ./cmd/nexus run-local --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000
```

## License

NexusGrid is licensed under the MIT License. See [LICENSE](LICENSE).
