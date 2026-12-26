# NexusGrid Multi-Machine Setup Guide

This guide covers provisioning development mTLS certificates, upgrading PostgreSQL, and running NexusGrid across multiple machines on a private LAN.

## 1. Provision Certificates

Use the portable `nexus cert` command (or `scripts/gen-certs.ps1` / `scripts/gen-certs.sh`):

```powershell
# 1. Initialize development CA (refuses to overwrite unless --force is passed)
go run ./cmd/nexus cert init-ca --out-dir certs --days 365

# 2. Issue controller server certificate with LAN DNS and IP SANs
go run ./cmd/nexus cert issue-controller `
  --ca-cert certs/ca.crt --ca-key certs/ca.key `
  --out-dir certs --name controller `
  --dns localhost,controller.lan --ip 127.0.0.1,192.168.1.10 --days 90

# 3. Issue worker and client certificates
go run ./cmd/nexus cert issue-worker --ca-cert certs/ca.crt --ca-key certs/ca.key --out-dir certs --id worker-1
go run ./cmd/nexus cert issue-worker --ca-cert certs/ca.crt --ca-key certs/ca.key --out-dir certs --id worker-2
go run ./cmd/nexus cert issue-client --ca-cert certs/ca.crt --ca-key certs/ca.key --out-dir certs --id client-1

# 4. Inspect any certificate
go run ./cmd/nexus cert inspect --cert certs/worker-1.crt
```

### Distribution & Key Handling

- **Controller host**: `ca.crt`, `controller.crt`, `controller.key` (mode `0600`), and `NEXUSGRID_DATABASE_URL` (local to the controller).
- **Worker host**: `ca.crt`, `worker-<id>.crt`, `worker-<id>.key`. Workers never need PostgreSQL credentials.
- **Client host**: `ca.crt`, `client-<id>.crt`, `client-<id>.key`.
- Never copy `ca.key` to worker or client machines. Generated `certs/`, `*.crt`, `*.key`, `*.pem` are excluded from Git.

## 2. Migrate PostgreSQL (Phase 04 -> Phase 05)

```powershell
go run ./cmd/migrate
```

Migration `0003_security_ownership.up.sql` adds `owner_id` to `jobs` and `job_submission_requests`, scopes `request_id` uniqueness per `owner_id`, and assigns `legacy:unowned` to pre-existing Phase 04 jobs.

## 3. Start Controller, Workers, and Client

### Controller (Linux or Windows)

```powershell
go run ./cmd/controller `
  --listen 192.168.1.10:9090 `
  --store postgres `
  --security-mode mtls `
  --tls-ca certs/ca.crt `
  --tls-cert certs/controller.crt `
  --tls-key certs/controller.key
```

### Workers (Remote Machine)

```bash
go run ./cmd/worker \
  --controller 192.168.1.10:9090 \
  --id worker-1 \
  --slots 2 \
  --tls-ca certs/ca.crt \
  --tls-cert certs/worker-1.crt \
  --tls-key certs/worker-1.key
```

### Client (`nexus` CLI)

```bash
go run ./cmd/nexus submit \
  --controller 192.168.1.10:9090 \
  --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000 --wait \
  --tls-ca certs/ca.crt \
  --tls-cert certs/client-1.crt \
  --tls-key certs/client-1.key
```

## 4. Configuration Precedence & Firewall

- CLI flags (`--security-mode`, `--tls-ca`, `--tls-cert`, `--tls-key`, `--server-name`) override environment variables (`NEXUSGRID_SECURITY_MODE`, `NEXUSGRID_TLS_CA`, `NEXUSGRID_TLS_CERT`, `NEXUSGRID_TLS_KEY`, `NEXUSGRID_TLS_SERVER_NAME`).
- Open TCP port `9090` (or your configured `--listen` port) **only** to your private LAN subnet; do not expose the controller to the public internet.
- Ensure NTP/time sync is active across controller and worker machines.

## 5. Troubleshooting

- **`Unauthenticated` / TLS handshake failure**: Verify `--tls-ca` matches the CA that signed both controller and peer certs, and that the controller cert includes the dialed IP/DNS in its SANs (or pass `--server-name`).
- **`PermissionDenied` on worker startup or RPC**: Ensure `--id` matches the `nexusgrid://worker/<id>` URI SAN in `--tls-cert`.
- **`NotFound` on `get` or `cancel`**: Jobs are isolated by client certificate identity (`owner_id`).
