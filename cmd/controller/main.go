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
	"github.com/ByteCraft0/NexusGrid/internal/controller"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runController(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func runController(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		return buildinfo.Run("controller", args, stdout, stderr)
	}

	fs := flag.NewFlagSet("controller", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var listenAddr string
	var storeBackend string
	fs.StringVar(&listenAddr, "listen", config.DefaultListenAddr, "Loopback gRPC listen address (e.g. 127.0.0.1:9090)")
	fs.StringVar(&storeBackend, "store", config.StoreBackendMemory, "Backing store backend (memory or postgres)")
	fs.Usage = func() {
		fmt.Fprintf(stdout, "NexusGrid controller %s\n", buildinfo.Version)
		fmt.Fprintln(stdout, "Usage:")
		fmt.Fprintln(stdout, "  controller --version")
		fmt.Fprintln(stdout, "  controller --help")
		fmt.Fprintf(stdout, "  controller --listen %s --store memory\n", config.DefaultListenAddr)
		fmt.Fprintf(stdout, "  controller --listen %s --store postgres\n", config.DefaultListenAddr)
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
		fmt.Fprintf(stderr, "controller: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	cfg := config.DefaultControllerConfig()
	cfg.ListenAddr = listenAddr
	cfg.StoreBackend = storeBackend
	if cfg.StoreBackend == config.StoreBackendPostgres {
		cfg.Database.URL = os.Getenv(config.EnvDatabaseURL)
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "controller: invalid configuration: %v\n", err)
		return 2
	}

	srv, err := controller.NewDefaultServer(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "controller: failed to initialize server: %v\n", err)
		return 1
	}

	addr, err := srv.Start()
	if err != nil {
		fmt.Fprintf(stderr, "controller: failed to listen on %s: %v\n", cfg.ListenAddr, err)
		return 1
	}

	fmt.Fprintf(stdout, "NexusGrid controller %s listening on %s (store=%s, trusted localhost mode)\n", buildinfo.Version, addr.String(), cfg.StoreBackend)

	<-ctx.Done()
	fmt.Fprintln(stdout, "NexusGrid controller shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(stderr, "controller: shutdown warning: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "NexusGrid controller stopped.")
	return 0
}
