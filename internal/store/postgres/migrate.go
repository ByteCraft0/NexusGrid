package postgres

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const (
	// migrationLockKey is a deterministic 64-bit advisory lock key for schema migrations.
	// Distinct from controllerAuthorityLockKey so migration serialization does not collide.
	migrationLockKey int64 = 0x4E58474D49475231 // "NXGMIGR1"
)

var (
	// ErrSchemaNotMigrated is returned when the database has not been migrated to the expected schema.
	ErrSchemaNotMigrated = errors.New("database schema is not migrated")

	// ErrUnsupportedSchemaVersion is returned when the database contains a newer or unknown schema version.
	ErrUnsupportedSchemaVersion = errors.New("unsupported database schema version")
)

// Migration represents a single versioned SQL migration.
type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

// MigrationStatus reports the outcome of a Migrate call.
type MigrationStatus struct {
	CurrentVersion int
	LatestVersion  int
	Applied        []int
}

// LoadMigrations loads and validates all embedded up-migrations in version order.
func LoadMigrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	var out []Migration
	seen := make(map[int]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		parts := strings.SplitN(strings.TrimSuffix(name, ".up.sql"), "_", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid migration filename %q", name)
		}
		ver, err := strconv.Atoi(parts[0])
		if err != nil || ver <= 0 {
			return nil, fmt.Errorf("invalid migration version in %q", name)
		}
		if prev, dup := seen[ver]; dup {
			return nil, fmt.Errorf("duplicate migration version %d (%q and %q)", ver, prev, name)
		}
		raw, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", name, err)
		}
		seen[ver] = name
		sum := sha256.Sum256(raw)
		out = append(out, Migration{
			Version:  ver,
			Name:     parts[1],
			SQL:      string(raw),
			Checksum: hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Version < out[j].Version
	})
	if len(out) == 0 {
		return nil, errors.New("no embedded migrations found")
	}
	return out, nil
}

// Migrate applies all pending embedded migrations transactionally under a PostgreSQL advisory lock.
// It never drops or resets existing data, and rejects unsupported newer schema versions.
func Migrate(ctx context.Context, pool *pgxpool.Pool) (MigrationStatus, error) {
	if pool == nil {
		return MigrationStatus{}, errors.New("postgres pool must not be nil")
	}
	migrations, err := LoadMigrations()
	if err != nil {
		return MigrationStatus{}, err
	}
	latest := migrations[len(migrations)-1].Version

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("acquire migration connection: %w", sanitizePGError(err))
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return MigrationStatus{}, fmt.Errorf("acquire migration advisory lock: %w", sanitizePGError(err))
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey)
	}()

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INT PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL DEFAULT '',
			applied_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
		)
	`); err != nil {
		return MigrationStatus{}, fmt.Errorf("ensure schema_migrations table: %w", sanitizePGError(err))
	}
	if _, err := conn.Exec(ctx, `
		ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum TEXT NOT NULL DEFAULT ''
	`); err != nil {
		return MigrationStatus{}, fmt.Errorf("ensure schema_migrations checksum column: %w", sanitizePGError(err))
	}

	appliedMap, maxApplied, err := readAppliedMigrations(ctx, conn.Conn())
	if err != nil {
		return MigrationStatus{}, err
	}
	if maxApplied > latest {
		return MigrationStatus{}, fmt.Errorf("%w: database version %d is newer than supported version %d", ErrUnsupportedSchemaVersion, maxApplied, latest)
	}

	known := make(map[int]Migration, len(migrations))
	for _, m := range migrations {
		known[m.Version] = m
	}
	for ver, rec := range appliedMap {
		m, ok := known[ver]
		if !ok {
			return MigrationStatus{}, fmt.Errorf("%w: unknown applied migration version %d (%q)", ErrUnsupportedSchemaVersion, ver, rec.Name)
		}
		if m.Name != rec.Name {
			return MigrationStatus{}, fmt.Errorf("%w: applied migration %d name %q does not match expected %q", ErrUnsupportedSchemaVersion, ver, rec.Name, m.Name)
		}
		if rec.Checksum != "" && rec.Checksum != m.Checksum {
			return MigrationStatus{}, fmt.Errorf("%w: applied migration %d (%s) checksum mismatch", ErrUnsupportedSchemaVersion, ver, rec.Name)
		}
	}

	var newlyApplied []int
	for _, m := range migrations {
		if rec, ok := appliedMap[m.Version]; ok {
			if rec.Checksum == "" {
				if _, err := conn.Exec(ctx, "UPDATE schema_migrations SET checksum = $2 WHERE version = $1", m.Version, m.Checksum); err != nil {
					return MigrationStatus{}, fmt.Errorf("backfill checksum for migration %d: %w", m.Version, sanitizePGError(err))
				}
			}
			continue
		}
		tx, err := conn.BeginTx(ctx, pgx.TxOptions{})
		if err != nil {
			return MigrationStatus{}, fmt.Errorf("begin migration %d: %w", m.Version, sanitizePGError(err))
		}
		if _, err := tx.Exec(ctx, m.SQL); err != nil {
			_ = tx.Rollback(ctx)
			return MigrationStatus{}, fmt.Errorf("apply migration %d (%s): %w", m.Version, m.Name, sanitizePGError(err))
		}
		if _, err := tx.Exec(ctx,
			"INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)",
			m.Version, m.Name, m.Checksum,
		); err != nil {
			_ = tx.Rollback(ctx)
			return MigrationStatus{}, fmt.Errorf("record migration %d (%s): %w", m.Version, m.Name, sanitizePGError(err))
		}
		if err := tx.Commit(ctx); err != nil {
			return MigrationStatus{}, fmt.Errorf("commit migration %d (%s): %w", m.Version, m.Name, sanitizePGError(err))
		}
		newlyApplied = append(newlyApplied, m.Version)
		maxApplied = m.Version
	}

	return MigrationStatus{
		CurrentVersion: maxApplied,
		LatestVersion:  latest,
		Applied:        newlyApplied,
	}, nil
}

// CheckSchemaCompatibility verifies that all expected migrations are applied and no unsupported version exists.
func CheckSchemaCompatibility(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	if pool == nil {
		return 0, errors.New("postgres pool must not be nil")
	}
	migrations, err := LoadMigrations()
	if err != nil {
		return 0, err
	}
	latest := migrations[len(migrations)-1].Version

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return 0, fmt.Errorf("acquire schema check connection: %w", sanitizePGError(err))
	}
	defer conn.Release()

	var exists bool
	if err := conn.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = 'schema_migrations'
		)
	`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("check schema_migrations existence: %w", sanitizePGError(err))
	}
	if !exists {
		return 0, fmt.Errorf("%w: schema_migrations table not found (run migrations first)", ErrSchemaNotMigrated)
	}

	applied, maxApplied, err := readAppliedMigrations(ctx, conn.Conn())
	if err != nil {
		return 0, err
	}
	if maxApplied > latest {
		return maxApplied, fmt.Errorf("%w: database version %d is newer than supported version %d", ErrUnsupportedSchemaVersion, maxApplied, latest)
	}
	for _, m := range migrations {
		rec, ok := applied[m.Version]
		if !ok {
			return maxApplied, fmt.Errorf("%w: missing migration %d (%s) (run migrations first)", ErrSchemaNotMigrated, m.Version, m.Name)
		}
		if rec.Name != m.Name {
			return maxApplied, fmt.Errorf("%w: migration %d name mismatch (%q != %q)", ErrUnsupportedSchemaVersion, m.Version, rec.Name, m.Name)
		}
		if rec.Checksum != "" && rec.Checksum != m.Checksum {
			return maxApplied, fmt.Errorf("%w: migration %d (%s) checksum mismatch", ErrUnsupportedSchemaVersion, m.Version, m.Name)
		}
	}
	return maxApplied, nil
}

type appliedMigration struct {
	Name     string
	Checksum string
}

func readAppliedMigrations(ctx context.Context, conn *pgx.Conn) (map[int]appliedMigration, int, error) {
	var hasChecksum bool
	if err := conn.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = 'schema_migrations'
			  AND column_name = 'checksum'
		)
	`).Scan(&hasChecksum); err != nil {
		return nil, 0, fmt.Errorf("inspect schema_migrations columns: %w", sanitizePGError(err))
	}

	query := "SELECT version, name, ''::TEXT AS checksum FROM schema_migrations ORDER BY version ASC"
	if hasChecksum {
		query = "SELECT version, name, checksum FROM schema_migrations ORDER BY version ASC"
	}
	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, 0, fmt.Errorf("query schema_migrations: %w", sanitizePGError(err))
	}
	defer rows.Close()

	applied := make(map[int]appliedMigration)
	maxVer := 0
	for rows.Next() {
		var ver int
		var name, checksum string
		if err := rows.Scan(&ver, &name, &checksum); err != nil {
			return nil, 0, fmt.Errorf("scan schema_migrations: %w", sanitizePGError(err))
		}
		applied[ver] = appliedMigration{Name: name, Checksum: checksum}
		if ver > maxVer {
			maxVer = ver
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate schema_migrations: %w", sanitizePGError(err))
	}
	return applied, maxVer, nil
}
