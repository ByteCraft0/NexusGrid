# NexusGrid

NexusGrid is an open-source distributed computing engine designed for parallel workload execution, pull-based task scheduling, worker coordination, fault tolerance, and system observability.

## Development Status

NexusGrid has implemented **Phase 05 (Secure Multi-Machine Computing)** on top of Phases 00–04:

- Versioned Protobuf and gRPC communication contracts (`api/nexus/v1/`)
- Centralized gRPC controller (`cmd/controller`, `internal/controller`) with `loopback` and `mtls` security modes
- Mutual TLS 1.2+ transport with strict X.509 EKU and `nexusgrid://<role>/<id>` URI SAN authentication (`internal/security`)
- Central RBAC enforcement and store-level client job ownership & worker session/attempt binding
- Durable PostgreSQL persistence (`internal/store/postgres`) with versioned migrations (`0001`–`0003`) and controller crash recovery
- Portable certificate provisioning (`nexus cert` and `scripts/gen-certs.{ps1,sh}`)
- Concurrent worker runtime (`cmd/worker`, `internal/worker`) with network-aware lease timing

## Documentation

- [Architecture](docs/architecture.md)
- [Communication Protocol](docs/protocol.md)
- [Development Setup](docs/development.md)
- [Security Architecture](docs/security.md)
- [Multi-Machine Setup](docs/multi-machine-setup.md)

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
