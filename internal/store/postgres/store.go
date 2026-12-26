package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// controllerAuthorityLockKey is a deterministic 64-bit advisory lock key for single-controller ownership.
	controllerAuthorityLockKey int64 = 0x4E58474354524C31 // "NXGCTRL1"

	maxTxRetries = 3
)

var validSchemaRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)

// Options configures a PostgresStore instance.
type Options struct {
	Database       config.DatabaseConfig
	Limits         store.StoreLimits
	HolderID       string
	SessionTimeout time.Duration
	// Schema optionally isolates all queries to a specific PostgreSQL schema (used by integration tests).
	Schema string
}

// PostgresStore is a durable, transactional PostgreSQL implementation of store.DistributedStore.
type PostgresStore struct {
	pool           *pgxpool.Pool
	dbCfg          config.DatabaseConfig
	limits         store.StoreLimits
	sessionTimeout time.Duration
	holderID       string
	schema         string

	authMu        sync.Mutex
	authConn      *pgx.Conn
	epoch         atomic.Int64
	authorityLost atomic.Bool
	closed        atomic.Bool
	stopCh        chan struct{}
	wg            sync.WaitGroup

	// testCommitHook is an optional whitebox fault-injection hook invoked around tx.Commit in tests.
	testCommitHook func(ctx context.Context, tx pgx.Tx) error
}

// NewPostgresStore connects to PostgreSQL, verifies schema compatibility, acquires exclusive
// controller authority, and runs startup recovery.
func NewPostgresStore(ctx context.Context, opts Options) (*PostgresStore, error) {
	if err := opts.Database.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", store.ErrInvalidStoreInput, err)
	}
	if opts.Schema != "" && !validSchemaRe.MatchString(opts.Schema) {
		return nil, fmt.Errorf("%w: invalid schema name %q", store.ErrInvalidStoreInput, opts.Schema)
	}

	policy := opts.Limits.RetryPolicy
	if policy.MaxAttempts == 0 {
		policy = config.DefaultRetryPolicy()
	}
	if err := policy.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", store.ErrInvalidStoreInput, err)
	}

	holderID := strings.TrimSpace(opts.HolderID)
	if holderID == "" {
		holderID = fmt.Sprintf("controller-%d", time.Now().UTC().UnixNano())
	}
	sessionTimeout := opts.SessionTimeout
	if sessionTimeout <= 0 {
		sessionTimeout = config.DefaultSessionTimeout
	}

	poolCfg, err := pgxpool.ParseConfig(opts.Database.URL)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed database URL", store.ErrInvalidStoreInput)
	}
	poolCfg.MaxConns = opts.Database.MaxConns
	poolCfg.MinConns = opts.Database.MinConns
	poolCfg.MaxConnLifetime = opts.Database.MaxConnLifetime
	poolCfg.MaxConnIdleTime = opts.Database.MaxConnIdleTime
	poolCfg.ConnConfig.ConnectTimeout = opts.Database.ConnectTimeout
	if opts.Schema != "" {
		if poolCfg.ConnConfig.RuntimeParams == nil {
			poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
		}
		poolCfg.ConnConfig.RuntimeParams["search_path"] = opts.Schema
	}

	connectCtx, cancel := context.WithTimeout(ctx, opts.Database.ConnectTimeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(connectCtx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("%w: connect pool: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
	}

	if err := pool.Ping(connectCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("%w: ping: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
	}

	if _, err := CheckSchemaCompatibility(connectCtx, pool); err != nil {
		pool.Close()
		return nil, err
	}

	st := &PostgresStore{
		pool:           pool,
		dbCfg:          opts.Database,
		limits:         opts.Limits,
		sessionTimeout: sessionTimeout,
		holderID:       holderID,
		schema:         opts.Schema,
		stopCh:         make(chan struct{}),
	}

	if err := st.acquireAuthority(connectCtx); err != nil {
		pool.Close()
		return nil, err
	}

	if err := st.SetRetryPolicy(policy); err != nil {
		_ = st.Close()
		return nil, err
	}

	if err := st.Recover(connectCtx); err != nil {
		_ = st.Close()
		return nil, err
	}

	st.wg.Add(1)
	go st.monitorAuthority()

	return st, nil
}

// Pool returns the underlying pgxpool.Pool (primarily for diagnostics and tests).
func (s *PostgresStore) Pool() *pgxpool.Pool {
	return s.pool
}

// AuthorityEpoch returns the fencing epoch held by this controller instance.
func (s *PostgresStore) AuthorityEpoch() int64 {
	return s.epoch.Load()
}

// IsAuthorityLost reports whether this store has lost exclusive controller authority.
func (s *PostgresStore) IsAuthorityLost() bool {
	return s.authorityLost.Load()
}

// Close releases the controller authority lock and closes the connection pool.
// Ready verifies that the PostgreSQL pool is open, controller authority is intact,
// the database responds to Ping, and the schema version is compatible.
func (s *PostgresStore) Ready(ctx context.Context) error {
	if s.closed.Load() {
		return errors.New("store closed")
	}
	if s.authorityLost.Load() {
		return store.ErrControllerFenced
	}
	if err := s.pool.Ping(ctx); err != nil {
		return fmt.Errorf("%w: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
	}
	if _, err := CheckSchemaCompatibility(ctx, s.pool); err != nil {
		return err
	}
	return nil
}

func (s *PostgresStore) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	close(s.stopCh)
	s.wg.Wait()

	s.authMu.Lock()
	if s.authConn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = s.authConn.Exec(ctx, "SELECT pg_advisory_unlock($1)", controllerAuthorityLockKey)
		_ = s.authConn.Close(ctx)
		cancel()
		s.authConn = nil
	}
	s.authMu.Unlock()

	if s.pool != nil {
		s.pool.Close()
	}
	return nil
}

func (s *PostgresStore) acquireAuthority(ctx context.Context) error {
	connCfg := s.pool.Config().ConnConfig.Copy()
	conn, err := pgx.ConnectConfig(ctx, connCfg)
	if err != nil {
		return fmt.Errorf("%w: acquire authority connection: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
	}

	var acquired bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", controllerAuthorityLockKey).Scan(&acquired); err != nil {
		_ = conn.Close(ctx)
		return fmt.Errorf("%w: acquire advisory lock: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
	}
	if !acquired {
		_ = conn.Close(ctx)
		return fmt.Errorf("%w: another controller already holds exclusive authority", store.ErrControllerFenced)
	}

	var epoch int64
	if err := conn.QueryRow(ctx, `
		UPDATE controller_authority
		SET epoch = epoch + 1,
		    holder_id = $1,
		    acquired_at = clock_timestamp(),
		    updated_at = clock_timestamp()
		WHERE id = 1
		RETURNING epoch
	`, s.holderID).Scan(&epoch); err != nil {
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock($1)", controllerAuthorityLockKey)
		_ = conn.Close(ctx)
		return fmt.Errorf("%w: advance controller fencing epoch: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
	}

	s.authMu.Lock()
	s.authConn = conn
	s.epoch.Store(epoch)
	s.authorityLost.Store(false)
	s.authMu.Unlock()
	return nil
}

func (s *PostgresStore) monitorAuthority() {
	defer s.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.authMu.Lock()
			conn := s.authConn
			s.authMu.Unlock()
			if conn == nil {
				s.authorityLost.Store(true)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			var stillOwned bool
			err := conn.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM pg_locks
					WHERE locktype = 'advisory'
					  AND objsubid = 1
					  AND pid = pg_backend_pid()
					  AND ((classid::bigint << 32) | (objid::bigint & x'ffffffff'::bigint)) = $1
				)
			`, controllerAuthorityLockKey).Scan(&stillOwned)
			cancel()
			if err != nil || !stillOwned {
				s.authorityLost.Store(true)
				return
			}
		}
	}
}

// SimulateAuthorityConnectionLoss closes the dedicated advisory-lock connection to test fencing behavior.
func (s *PostgresStore) SimulateAuthorityConnectionLoss(ctx context.Context) error {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.authConn != nil {
		err := s.authConn.Close(ctx)
		s.authConn = nil
		s.authorityLost.Store(true)
		return err
	}
	s.authorityLost.Store(true)
	return nil
}

func (s *PostgresStore) withAuthTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if s.closed.Load() || s.authorityLost.Load() {
		return fmt.Errorf("%w: controller no longer holds exclusive authority", store.ErrControllerFenced)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	txCtx, cancel := context.WithTimeout(ctx, s.dbCfg.TxTimeout)
	defer cancel()

	var lastErr error
	for attempt := 0; attempt < maxTxRetries; attempt++ {
		if s.closed.Load() || s.authorityLost.Load() {
			return fmt.Errorf("%w: controller no longer holds exclusive authority", store.ErrControllerFenced)
		}
		err := s.runSingleAuthTx(txCtx, fn)
		if err == nil {
			return nil
		}
		if isRetryablePGError(err) && txCtx.Err() == nil {
			lastErr = err
			continue
		}
		return err
	}
	return lastErr
}

func (s *PostgresStore) runSingleAuthTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return mapPGError(err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	var currentEpoch int64
	if err := tx.QueryRow(ctx, "SELECT epoch FROM controller_authority WHERE id = 1 FOR SHARE").Scan(&currentEpoch); err != nil {
		return mapPGError(err)
	}
	heldEpoch := s.epoch.Load()
	if currentEpoch != heldEpoch || s.authorityLost.Load() {
		s.authorityLost.Store(true)
		return fmt.Errorf("%w: fencing epoch mismatch (held=%d, current=%d)", store.ErrControllerFenced, heldEpoch, currentEpoch)
	}

	if err := fn(ctx, tx); err != nil {
		return err
	}
	if s.testCommitHook != nil {
		return s.testCommitHook(ctx, tx)
	}
	if err := tx.Commit(ctx); err != nil {
		return mapPGError(err)
	}
	return nil
}

func (s *PostgresStore) withReadTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if s.closed.Load() {
		return fmt.Errorf("%w: store is closed", store.ErrDatabaseUnavailable)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	txCtx, cancel := context.WithTimeout(ctx, s.dbCfg.QueryTimeout)
	defer cancel()

	tx, err := s.pool.BeginTx(txCtx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return mapPGError(err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	if err := fn(txCtx, tx); err != nil {
		return err
	}
	if err := tx.Commit(txCtx); err != nil {
		return mapPGError(err)
	}
	return nil
}

// NextJobID atomically allocates a durable, monotonically increasing job ID across restarts.
func (s *PostgresStore) NextJobID() (domain.JobID, error) {
	var seq int64
	err := s.withAuthTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		seq, err = nextSequenceTx(ctx, tx, "job")
		return err
	})
	if err != nil {
		return "", err
	}
	return domain.JobID(fmt.Sprintf("job-%06d", seq)), nil
}

func isRetryablePGError(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "40P01" || pgErr.Code == "40001"
	}
	return false
}

func mapPGError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %v", store.ErrDatabaseUnavailable, err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Errorf("%w: postgres error %s: %s", store.ErrDatabaseUnavailable, pgErr.Code, pgErr.Message)
	}
	return fmt.Errorf("%w: %v", store.ErrDatabaseUnavailable, sanitizePGError(err))
}

// SanitizeError redacts embedded PostgreSQL credentials from an error message.
func SanitizeError(err error) error {
	return sanitizePGError(err)
}

func sanitizePGError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, scheme := range []string{"postgres://", "postgresql://"} {
		for {
			idx := strings.Index(msg, scheme)
			if idx < 0 {
				break
			}
			end := strings.IndexAny(msg[idx:], " \t\r\n'\"")
			if end < 0 {
				end = len(msg) - idx
			}
			rawURL := msg[idx : idx+end]
			u, parseErr := url.Parse(rawURL)
			var replacement string
			if parseErr == nil && u.User != nil {
				if _, hasPass := u.User.Password(); hasPass {
					u.User = url.UserPassword(u.User.Username(), "REDACTED")
					replacement = u.String()
				} else {
					replacement = rawURL
				}
			} else {
				replacement = "<redacted-url>"
			}
			if replacement == rawURL {
				break
			}
			msg = msg[:idx] + replacement + msg[idx+end:]
		}
	}
	return errors.New(msg)
}
