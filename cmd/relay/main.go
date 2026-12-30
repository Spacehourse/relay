// Command relay is the entry point of the Relay webhook delivery service.
//
// It follows the standard Go service shape:
//
//	main() -> run() error -> build deps -> run server -> shutdown
//
// Keeping main() tiny and pushing everything into run() error means we can
// unit-test the whole wiring without calling os.Exit.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spacehourse/relay/internal/config"
	"github.com/spacehourse/relay/internal/httpserver"
	"github.com/spacehourse/relay/internal/logger"
)

// version is stamped at build time:
//
//	go build -ldflags "-X main.version=1.4.2" ./cmd/relay
//
// If you just run `go run`, it stays "dev".
var version = "dev"

func main() {
	if err := run(); err != nil {
		// The logger may not exist yet, so write straight to stderr.
		fmt.Fprintf(os.Stderr, "relay: fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// 1. Configuration — fail fast, before we open any sockets.
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// 2. Logger.
	log, err := logger.New(cfg.LogLevel, cfg.LogFormat)
	if err != nil {
		return err
	}
	log = log.With("service", "relay", "env", cfg.Env, "version", version)

	// 3. A context that is cancelled on Ctrl+C (Windows) or SIGTERM (Linux,
	//    Docker stop, Kubernetes pod termination). signal.NotifyContext also
	//    restores the default behaviour on the *second* signal, so pressing
	//    Ctrl+C twice still force-kills a hung process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("starting",
		"addr", cfg.Addr(),
		"log_level", cfg.LogLevel,
		"log_format", cfg.LogFormat,
	)

	// 4. Wire dependencies. Later phases will add a Postgres pool, a Redis
	//    client and a queue here, and pass them into NewHandlers.
	handlers := httpserver.NewHandlers(version)

	srv := httpserver.New(cfg.Addr(), httpserver.Router(log, handlers), httpserver.Timeouts{
		Read:     cfg.HTTPReadTimeout,
		Write:    cfg.HTTPWriteTimeout,
		Idle:     cfg.HTTPIdleTimeout,
		Shutdown: cfg.HTTPShutdownTimeout,
	}, log)

	// 5. Block until the context is cancelled, then shut down gracefully.
	if err := srv.Run(ctx); err != nil {
		return fmt.Errorf("http server: %w", err)
	}

	log.Info("stopped cleanly")
	return nil
}
