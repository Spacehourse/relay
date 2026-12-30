// Package httpserver wires the HTTP transport: router, middleware and the
// graceful start/stop lifecycle.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Timeouts groups every timeout the HTTP server needs.
//
// These are not optional. Without ReadTimeout a client that opens a
// connection and sends one byte per minute holds a goroutine forever — that
// is how services get exhausted under a slowloris attack.
type Timeouts struct {
	// Read covers reading the entire request, headers and body.
	Read time.Duration
	// Write covers writing the response.
	Write time.Duration
	// Idle is the max time between keep-alive requests.
	Idle time.Duration
	// Shutdown is how long we wait for in-flight requests to finish when
	// the process is asked to stop.
	Shutdown time.Duration
}

// Server owns an *http.Server and its lifecycle.
type Server struct {
	srv             *http.Server
	log             *slog.Logger
	shutdownTimeout time.Duration
}

// New builds a Server that will listen on addr and serve handler.
func New(addr string, handler http.Handler, t Timeouts, log *slog.Logger) *Server {
	return &Server{
		srv: &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadTimeout:       t.Read,
			ReadHeaderTimeout: t.Read,
			WriteTimeout:      t.Write,
			IdleTimeout:       t.Idle,
			// Route net/http's own error output through our structured logger.
			ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelError),
		},
		log:             log,
		shutdownTimeout: t.Shutdown,
	}
}

// Run binds to the configured address and then serves.
//
// Splitting "bind" from "serve" is deliberate: it lets tests bind to port 0
// (the OS picks a free one) and still call the exact same Serve logic.
func (s *Server) Run(ctx context.Context) error {
	// net.ListenConfig.Listen takes a context so that a slow DNS resolution
	// cannot block startup forever. golangci-lint's `noctx` enforces this.
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.srv.Addr)
	if err != nil {
		return fmt.Errorf("bind %s: %w", s.srv.Addr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve accepts connections on ln and blocks until ctx is cancelled or the
// server fails. It always closes ln.
//
// On cancellation it stops accepting new connections, waits up to
// shutdownTimeout for in-flight requests to complete, and only then forces
// everything closed. This is what makes zero-downtime deploys possible:
// Kubernetes sends SIGTERM, we finish what we started, the process exits 0.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	// Buffered so the goroutine below never blocks, even if we already
	// returned via the ctx.Done() branch.
	errCh := make(chan error, 1)

	go func() {
		s.log.Info("http server listening", "addr", ln.Addr().String())
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("serve: %w", err)
			return
		}
		errCh <- nil // normal close
	}()

	select {
	case err := <-errCh:
		// ListenAndServe returned on its own: either a real failure
		// (port busy) or the server was closed under us.
		return err
	case <-ctx.Done():
		s.log.Info("shutdown signal received, draining connections",
			"reason", ctx.Err().Error(),
			"timeout", s.shutdownTimeout.String(),
		)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.shutdownTimeout)
	defer cancel()

	if err := s.srv.Shutdown(shutdownCtx); err != nil {
		// Timed out or failed: close listeners immediately. We accept that
		// a few requests may be dropped — better than hanging forever.
		_ = s.srv.Close()
		return fmt.Errorf("graceful shutdown failed within %s: %w", s.shutdownTimeout, err)
	}

	s.log.Info("http server stopped")
	return nil
}
