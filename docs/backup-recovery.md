# NexusGrid Backup, Restoration & Disaster Recovery

## Logical Backup

Use `scripts/backup-postgres.ps1` (Windows) or `scripts/backup-postgres.sh` (Linux/macOS) to create a PostgreSQL custom-format (`--format=custom`) logical backup, validate its table of contents via `pg_restore --list`, and generate a `.sha256` checksum file.

```powershell
# Docker PostgreSQL container (default: nexusgrid-postgres)
.\scripts\backup-postgres.ps1 -OutputFile C:\backups\nexusgrid-2026-12-27.dump -Database nexusgrid
```

```bash
# Linux / macOS
./scripts/backup-postgres.sh --output /var/backups/nexusgrid-2026-12-27.dump --database nexusgrid
```

## Restoration & Safeguards

`scripts/restore-postgres.ps1` and `scripts/restore-postgres.sh` enforce strict safety checks:
- Require an explicit target database (`-TargetDatabase` / `--target-db`) and explicit `-Confirm RESTORE` / `--confirm RESTORE`.
- Refuse protected database names (`nexusgrid`, `postgres`, `template0`, `template1`) unless `-AllowProtectedTarget` / `--allow-protected-target` is explicitly supplied.
- Verify the `.sha256` checksum and `pg_restore --list` archive integrity before modifying the target database.
- Never delete Docker volumes or drop databases automatically.

```powershell
# Restore into an isolated verification database
.\scripts\restore-postgres.ps1 -InputFile C:\backups\nexusgrid-2026-12-27.dump -TargetDatabase nexusgrid_restore_verify -Confirm RESTORE -PgUser nexusgrid_app
```

## Post-Restore Verification

1. Verify schema compatibility: `migrate --check` (with `NEXUSGRID_DATABASE_URL` pointing to the restored database).
2. Start the controller against the restored database; startup recovery will preserve completed jobs, task results, attempt history, and idempotency keys without resurrecting expired leases or stale worker ownership.

## Limitations

- Logical `pg_dump` backups capture state at the moment the snapshot begins; jobs submitted after the backup starts are not included (non-zero RPO).
- For production deployments requiring point-in-time recovery, pair periodic `pg_dump` snapshots with PostgreSQL WAL archiving.
