package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/store/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runMigrate(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func runMigrate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		return buildinfo.Run("migrate", args, stdout, stderr)
	}

	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var checkOnly bool
	var useTestEnv bool
	fs.BoolVar(&checkOnly, "check", false, "Verify schema compatibility without applying migrations")
	fs.BoolVar(&useTestEnv, "test-db", false, "Read connection URL from NEXUSGRID_TEST_DATABASE_URL instead of NEXUSGRID_DATABASE_URL")
	fs.Usage = func() {
		fmt.Fprintf(stdout, "NexusGrid migrate %s\n", buildinfo.Version)
		fmt.Fprintln(stdout, "Usage:")
		fmt.Fprintln(stdout, "  migrate --version")
		fmt.Fprintln(stdout, "  migrate --help")
		fmt.Fprintln(stdout, "  migrate [--check] [--test-db]")
		fs.PrintDefaults()
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fs.Usage()
		return 0
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "migrate: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	envVar := config.EnvDatabaseURL
	if useTestEnv {
		envVar = config.EnvTestDatabaseURL
	}
	dbCfg := config.DefaultDatabaseConfig()
	dbCfg.URL = os.Getenv(envVar)
	if err := dbCfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "migrate: invalid database configuration (%s): %v\n", envVar, err)
		return 2
	}

	connCtx, cancel := context.WithTimeout(ctx, dbCfg.ConnectTimeout+dbCfg.TxTimeout)
	defer cancel()

	poolCfg, err := pgxpool.ParseConfig(dbCfg.URL)
	if err != nil {
		fmt.Fprintln(stderr, "migrate: malformed database URL")
		return 2
	}
	poolCfg.MaxConns = 2
	poolCfg.MinConns = 1
	poolCfg.ConnConfig.ConnectTimeout = dbCfg.ConnectTimeout

	pool, err := pgxpool.NewWithConfig(connCtx, poolCfg)
	if err != nil {
		fmt.Fprintf(stderr, "migrate: failed to connect: %v\n", postgres.SanitizeError(err))
		return 1
	}
	defer pool.Close()

	if err := pool.Ping(connCtx); err != nil {
		fmt.Fprintln(stderr, "migrate: database ping failed")
		return 1
	}

	if checkOnly {
		ver, err := postgres.CheckSchemaCompatibility(connCtx, pool)
		if err != nil {
			fmt.Fprintf(stderr, "migrate: schema check failed (current=%d): %v\n", ver, err)
			return 1
		}
		fmt.Fprintf(stdout, "NexusGrid schema compatible (version=%d)\n", ver)
		return 0
	}

	st, err := postgres.Migrate(connCtx, pool)
	if err != nil {
		fmt.Fprintf(stderr, "migrate: failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "NexusGrid migrations complete (current=%d, latest=%d, newly_applied=%v)\n",
		st.CurrentVersion, st.LatestVersion, st.Applied)
	return 0
}
