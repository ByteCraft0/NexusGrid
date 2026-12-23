# NexusGrid

NexusGrid is an open-source distributed computing engine designed for parallel workload execution, pull-based task scheduling, worker coordination, fault tolerance, and system observability.

## Development Status

NexusGrid is in **Phase 00 (Foundation)**. The repository currently provides:

- Versioned Protobuf and gRPC communication contracts (`api/nexus/v1/`)
- Reproducible Protobuf code generation tooling (`scripts/`)
- Shared domain, workload, and loopback-only configuration boundaries (`internal/`)
- Executable entrypoints (`cmd/controller`, `cmd/worker`, `cmd/nexus`) supporting `--version` and `--help`
- Foundation unit tests and GitHub Actions CI configuration (`.github/workflows/ci.yml`)

The runtime scheduler, worker execution engine, gRPC listeners, and persistent storage are planned for subsequent phases and are not yet implemented.

## Documentation

- [Architecture](docs/architecture.md)
- [Communication Protocol](docs/protocol.md)
- [Development Setup](docs/development.md)

## Quick Verification

```powershell
go test -count=1 -v ./...
go build ./...
go run ./cmd/controller --version
go run ./cmd/worker --version
go run ./cmd/nexus --version
```

## License

NexusGrid is licensed under the MIT License. See [LICENSE](LICENSE).
