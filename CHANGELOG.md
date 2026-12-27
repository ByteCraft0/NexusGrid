# Changelog

All notable changes to NexusGrid are documented in this file.

## [1.0.0] — Phase 07: Production Readiness & Release Preparation

### Added
- **Production Configuration Profile** (`internal/config`, `cmd/controller`): Explicit `development` vs `production` profile (`--profile` / `NEXUSGRID_PROFILE`), enforcing PostgreSQL persistence and explicit mTLS in production with fail-closed validation of all timeouts and resource limits.
- **Observability & Operational Health** (`internal/observability`): Structured `log/slog` logging (`NEXUSGRID_LOG_LEVEL`, `NEXUSGRID_LOG_FORMAT=text|json`), `/healthz` and `/readyz` endpoints on controller, worker, and gateway, and bounded Prometheus `/metrics` exposition on controller (`--ops-listen`).
- **Docker Production Packaging**: Multi-stage `Dockerfile` (`migrate`, `controller`, `worker`, `gateway`) using minimal non-root `alpine:3.21` images with read-only root filesystems, and `compose.prod.yaml` with distinct per-worker mTLS identities.
- **Backup & Disaster Recovery Tooling**: Cross-platform `scripts/backup-postgres.{ps1,sh}` and `scripts/restore-postgres.{ps1,sh}` with SHA-256 verification, `pg_restore --list` validation, and protected-database safeguards.
- **Release Engineering**: Cross-platform release packaging (`scripts/build-release.{ps1,sh}` for `windows/amd64`, `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`), unified `buildinfo.Version` injection, and `.github/workflows/release.yml`.
- **Documentation**: `docs/production-deployment.md`, `docs/observability.md`, `docs/backup-recovery.md`, `docs/runbook.md`, and updated root `README.md`.

### Fixed
- **Backend Package Discovery**: Scoped Go verification scripts (`scripts/verify-backend.{ps1,sh}`) and CI (`.github/workflows/ci.yml`) to `./api/... ./cmd/... ./internal/... ./tests/...`, preventing traversal of `web/node_modules/flatted/golang/pkg/flatted`.
- **Worker Instance ID Generation**: Removed silent timestamp+sequence fallback in `internal/worker`; `newInstanceID` now fails closed if `crypto/rand.Read` is unavailable.
- **Gateway CLI**: Added environment variable fallbacks, `--help`, and unexpected positional argument rejection in `cmd/gateway`.

## [0.1.0–0.6.0] — Phases 00–06

- **Phase 00**: Protobuf/gRPC contracts (`api/nexus/v1`), configuration & domain types.
- **Phase 01**: Deterministic local execution engine and `count_primes_v1` workload.
- **Phase 02**: Pull-based distributed scheduler, multi-worker & multi-slot execution, worker registration and heartbeats.
- **Phase 03**: Lease renewal, authoritative attempt deadlines, bounded retries, worker-loss recovery, and idempotent RPCs.
- **Phase 04**: Transactional PostgreSQL persistence (`internal/store/postgres`), versioned migrations (`0001`–`0004`), and controller crash recovery.
- **Phase 05**: Mutual TLS 1.2+, URI SAN principal identity (`client`, `worker`, `observer`), client ownership & observer isolation, and deterministic multi-process acceptance tests.
- **Phase 06**: `ManagementService`, loopback-only HTTP gateway, React/TypeScript operational dashboard & landing page, enhanced `nexus` CLI, and installable Python SDK (`nexusgrid-sdk`).

## Known Limitations & Supported Topology
- Single authoritative controller per cluster (PostgreSQL advisory-lock fenced; no active-active multi-controller clustering).
- Supported workload: `count_primes_v1` (no arbitrary remote code execution).
- HTTP gateway binds strictly to loopback (`127.0.0.1` / `localhost` / `::1`); remote dashboard access requires an SSH tunnel or authenticating reverse proxy.
- Physical multi-machine LAN execution was not run in this environment (single-host multi-process and Docker network topologies verified; see `docs/multi-machine-setup.md`).
