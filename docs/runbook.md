# NexusGrid Operational Runbook

## 1. Controller Unavailable
- **Symptoms**: Workers log `reconnecting`, `nexus` CLI returns `Unavailable`, gateway `/readyz` returns `503`.
- **Checks**: Verify controller process/container status, `GET /healthz` and `GET /readyz` on ops port (`9091`), and controller logs.
- **Action**: Restart controller. PostgreSQL-backed state recovers automatically on startup.

## 2. Worker Unavailable
- **Symptoms**: Jobs stay `PENDING`/`RUNNING` without progress; `nexusgrid_active_workers` drops; worker `/readyz` returns `503`.
- **Checks**: Inspect worker logs and `nexus workers` output.
- **Action**: Restart worker. Once its previous session expires (`SessionTimeout`, default 15s), the worker re-registers and unfinished tasks are reassigned.

## 3. PostgreSQL Unavailable
- **Symptoms**: Controller `/readyz` returns `503`; `nexusgrid_db_errors_total` increments; RPCs return `Unavailable`.
- **Checks**: `docker ps` / `pg_isready`, disk space, connection pool saturation.
- **Action**: Restore PostgreSQL service. Do not delete `nexusgrid-postgres-data`. Controller connections recover automatically or upon controller restart.

## 4. Expired Certificate
- **Symptoms**: `controller` or `worker` refuses to start (`certificate has expired`), or mTLS handshakes fail with `Unauthenticated`.
- **Checks**: `nexus cert inspect --cert <path.crt>`.
- **Action**: Re-issue leaf certificate with `nexus cert issue-{controller,worker,client,observer}` signed by the same CA, mount/deploy, and restart the affected component.

## 5. Authorization Failure
- **Symptoms**: `PermissionDenied` or `Unauthenticated` in client/worker/gateway logs.
- **Checks**: Verify URI SAN (`nexusgrid://<role>/<id>`) with `nexus cert inspect`, confirm worker `--id` matches certificate ID, and confirm client vs observer role boundaries.

## 6. Lease Expiry
- **Symptoms**: Controller logs `controller sweeper processed expirations`, `nexusgrid_lease_expirations_total` increments.
- **Checks**: Check worker CPU/network saturation or task chunk sizes exceeding `LeaseDuration` (15s) / `AttemptDeadline` (60s).
- **Action**: Reduce `--chunk-size` or adjust lease configuration if legitimate tasks exceed deadlines.

## 7. Retry Exhaustion
- **Symptoms**: Job transitions to `JOB_STATE_FAILED` after `MaxAttempts` (default 3).
- **Checks**: Inspect `nexus status --job-id <id>` or dashboard job details for attempt failure codes (`execution_error`, `lease_expired`, etc.).

## 8. Failed Migrations
- **Symptoms**: `migrate` exits non-zero or controller refuses startup (`database schema is not migrated`).
- **Checks**: Run `migrate --check` and inspect PostgreSQL permissions (table owner vs `nexusgrid_app`).
- **Action**: Fix database connectivity/permissions and re-run `migrate`. Never manually edit `schema_migrations`.

## 9. Controller Restart
- **Procedure**: Send `SIGTERM`/`SIGINT` (or `docker compose restart controller`). Controller drains in-flight RPCs up to `ShutdownTimeout` (5s), releases the PostgreSQL advisory lock, and on restart reconciles active leases/sessions.

## 10. Backup and Restore
- **Procedure**: Follow [Backup & Recovery](backup-recovery.md) using `scripts/backup-postgres.{ps1,sh}` and `scripts/restore-postgres.{ps1,sh}`. Always test restoration into an isolated database before touching production.

## 11. Graceful Shutdown
- **Procedure**: Send `SIGTERM` or `Ctrl+C`. Controller stops accepting new RPCs, drains active requests within `ShutdownTimeout`, stops the ops HTTP server, and closes the PostgreSQL pool. Workers cancel active slot contexts and exit cleanly.
