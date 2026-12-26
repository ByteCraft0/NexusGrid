# NexusGrid Security Architecture (Phase 05)

NexusGrid Phase 05 transforms the trusted localhost runtime into an authenticated, encrypted multi-machine distributed execution system for private networks.

## 1. Security Modes

| Mode | Listener Scope | Transport | Authentication |
|---|---|---|---|
| `loopback` | Loopback only (`127.0.0.1`, `::1`, `localhost`) | Plaintext gRPC | Synthetic `loopback:client` / `loopback:worker` |
| `mtls` | Loopback or private LAN (`0.0.0.0:9090`, LAN IP) | Mutual TLS 1.2+ (TLS 1.3 preferred) | Verified X.509 certificate + URI SAN |

Plaintext gRPC is **never** permitted on a non-loopback listener. Incomplete or invalid TLS configuration fails closed at startup.

## 2. Certificate & Identity Model

Identity and role are derived strictly from verified X.509 certificates (`internal/security`):

- **Extended Key Usage (EKU)**:
  - Controller server certificates must carry `ExtKeyUsageServerAuth` and at least one DNS or IP SAN.
  - Client and worker certificates must carry `ExtKeyUsageClientAuth` and must **not** carry `ExtKeyUsageServerAuth`.
- **URI SAN Format**:
  - Exactly one `nexusgrid://<role>/<id>` URI SAN is required on client/worker certificates:
    - Client: `nexusgrid://client/<client-id>` -> canonical principal `client:<client-id>`
    - Worker: `nexusgrid://worker/<worker-id>` -> canonical principal `worker:<worker-id>`
  - Arbitrary `CommonName` values and user-controlled gRPC metadata are **never** trusted for identity or authorization.
  - Certificates with zero or multiple URI SANs, invalid schemes, or expired validity windows are rejected.

## 3. RPC Authorization Matrix

Enforced centrally by the gRPC unary/stream/unknown-service interceptors (`internal/controller/auth.go`) and atomically at the authoritative store boundary (`MemoryStore` and `PostgresStore`):

| RPC | Client | Worker | Unauthenticated / Unknown |
|---|---|---|---|
| `JobService/SubmitJob` | Allowed | `PermissionDenied` | `Unauthenticated` |
| `JobService/GetJob` | Own jobs only (`NotFound` otherwise) | `PermissionDenied` | `Unauthenticated` |
| `JobService/CancelJob` | Own jobs only (`NotFound` otherwise) | `PermissionDenied` | `Unauthenticated` |
| `WorkerService/RegisterWorker` | `PermissionDenied` | Allowed (`worker_id` == cert ID) | `Unauthenticated` |
| `WorkerService/Heartbeat` | `PermissionDenied` | Own session only | `Unauthenticated` |
| `WorkerService/ClaimTask` | `PermissionDenied` | Own session only | `Unauthenticated` |
| `WorkerService/RenewLease` | `PermissionDenied` | Own attempt only | `Unauthenticated` |
| `WorkerService/ReportResult` | `PermissionDenied` | Own attempt only | `Unauthenticated` |
| Unknown / Stream RPC | `PermissionDenied` | `PermissionDenied` | `PermissionDenied` |

## 4. Client Isolation & Legacy Migration

- Every submitted job records `owner_id` (e.g. `client:alice`).
- `SubmitJob` request-ID deduplication is scoped to `(owner_id, request_id)` so independent clients using identical `request_id` values never collide or expose each other's jobs.
- `GetJob` and `CancelJob` return `NotFound` for both non-existent jobs and jobs owned by another principal (non-enumerating).
- Migration `0003_security_ownership.up.sql` backfills existing Phase 04 jobs with `owner_id = 'legacy:unowned'`, ensuring legacy localhost jobs never become accessible to remote authenticated clients.

## 5. Worker Session & Attempt Ownership

- Workers can only register, heartbeat, claim, renew leases, and report results for their own certificate-bound `worker_id`.
- Cross-worker session impersonation, attempt renewal, result reporting, and historical replay are rejected with `PermissionDenied`.
- Certificate renewal for the same `nexusgrid://worker/<id>` preserves durable ownership records.

## 6. Network Resource Protection & Timing

- Bounded gRPC message size (`--max-message-size`, default 4 MiB), `MaxConcurrentStreams` (128), `MaxConcurrentRequests` (256), and keepalive enforcement.
- Workers anchor relative lease renewal calculations to `callSentAt` (before sending `RenewLease`), preventing delayed RPC responses from extending local execution past the controller's authoritative lease window.

## 7. Known Security Limitations

- **Certificates marked as CA**: Certificates with `IsCA=true` are rejected as participant identities or controller server certificates.
- **Certificate Expiration & Rotation**:
  - Expired or not-yet-valid certificates are rejected during TLS handshakes, at startup (`LoadServerTLSConfig` / `LoadClientTLSConfig`), and on every RPC (`ExtractPrincipalFromCert` validates `NotBefore`/`NotAfter` against current UTC time).
  - Rotating a participant certificate with the same `nexusgrid://<role>/<id>` URI SAN preserves durable ownership (jobs for clients; sessions/attempts for workers).
  - **Established connection limitation**: TLS credentials are loaded at process startup and negotiated during the TLS handshake. Replacing certificate files on disk does not hot-reload existing gRPC/HTTP2 connections; participants must reconnect or restart to present rotated certificates, and an already-established connection remains open until closed or until its negotiated leaf certificate expires (at which point `ExtractPrincipalFromCert` rejects subsequent RPCs with `Unauthenticated`).
- **Private-network scope**: Designed for trusted private LANs; not hardened for public internet exposure.
- **Development PKI**: `nexus cert` provides a local ECDSA P-256 development CA without automated CRL/OCSP revocation. To revoke a compromised credential, rotate the CA or replace affected certificates and restart participants.
- **Computational trust**: Mutual TLS authenticates participants; it does not verify computational correctness against malicious/Byzantine workers.
- **Clock synchronization**: Multi-machine deployments require NTP/time synchronization within a few seconds so workers do not falsely reject valid controller `lease_expires_at` timestamps.
