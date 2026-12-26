# NexusGrid Operational Dashboard & Secure Gateway

NexusGrid Phase 06 provides a browser-facing React + TypeScript operational dashboard served through a loopback-only Go HTTP gateway (`cmd/gateway`).

## Security Architecture

- **Loopback-only listener**: `cmd/gateway` refuses non-loopback `--listen` addresses (default `127.0.0.1:8080`). Local browser access does not provide public multi-tenant web hosting, and loopback HTTP does not isolate mutually untrusted local applications or services by port alone.
- **One-time bootstrap authentication**: On startup, `cmd/gateway` generates a cryptographically random, short-lived bootstrap token and emits it once (or writes it to `--bootstrap-file` with `0600` permissions). Exchanging the token via `POST /api/auth/bootstrap` sets an `HttpOnly`, `SameSite=Strict` session cookie (`nexusgrid_session_<suffix>`, uniquely named per gateway instance so host-scoped browser cookies do not collide across local ports) and returns an in-memory CSRF token. All `/api/` responses include `Cache-Control: no-store`.
- **No browser secrets**: Private mTLS keys, certificates, database URLs, and bootstrap secrets are never sent to the browser or bundled into `web/dist`.
- **RBAC isolation**: Client operations (`JobService`) and read-only cluster monitoring (`ManagementService`) use separate explicitly configured mTLS identities (`--client-cert`/`--client-key` and `--observer-cert`/`--observer-key`). The gateway never elevates a client's privileges.
- **HTTP hardening**: Strict `Host` validation (DNS rebinding protection), `Origin` validation, `X-CSRF-Token` verification on mutations, `Content-Security-Policy`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, 64 KiB JSON body limits, and bounded RPC timeouts.

## Starting the Gateway

```bash
go run ./cmd/gateway \
  --listen 127.0.0.1:8080 \
  --controller 127.0.0.1:9090 \
  --security-mode mtls \
  --tls-ca certs/ca.crt \
  --server-name localhost \
  --client-cert certs/alice.crt \
  --client-key certs/alice.key \
  --observer-cert certs/ops.crt \
  --observer-key certs/ops.key \
  --static-dir web/dist
```

Open `http://127.0.0.1:8080/app` and paste the one-time bootstrap token printed by `cmd/gateway`.

## Dashboard Views

- `/` — Public landing page with 5-step hero choreography, architecture explorer, and an explicitly labeled illustrative `count_primes_v1` demonstration (`1..100000`, `chunk_size=25000`, `9592` primes).
- `/app` — **Overview**: Owner-scoped job counts, task progression, recent activity, authorized cluster capacity, and honest `Unavailable` state for unexposed host CPU/RAM/network metrics.
- `/app/jobs` — **Jobs**: Workload submission (`count_primes_v1`), idempotency key preservation, search/state filters, server-side pagination, and cancellation.
- `/app/jobs/:jobId` — **Execution Explorer**: Per-task partition ranges, attempt history, failed-vs-recovered comparison when backed by persisted attempts, and task inspection drawer.
- `/app/workers` — **Workers (Observer)**: Read-only worker session, slot occupancy, and heartbeat monitoring.
- `/app/cluster` — **Cluster Topology (Observer)**: Interactive pan/zoom/filter topology map with accessible list alternative.
- `/app/events` — **Events & Activity**: Chronological activity distinguishing `AUTHORITATIVE` database records from `DERIVED` summaries.
- `/app/settings` — **Settings**: Read-only controller/identity metadata and editable local UI preferences (theme, reduced motion, polling interval).
