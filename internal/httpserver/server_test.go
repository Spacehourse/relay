package httpserver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/spacehourse/relay/internal/logger"
)

// fastTimeouts are used by most tests: short enough to keep the suite quick,
// long enough not to be flaky on a loaded CI machine.
func fastTimeouts() Timeouts {
	return Timeouts{
		Read:     2 * time.Second,
		Write:    2 * time.Second,
		Idle:     2 * time.Second,
		Shutdown: 5 * time.Second,
	}
}

// listenLocal binds an OS-assigned free port on loopback.
// Using port 0 means tests never collide with each other or with a
// developer's running instance.
func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// get performs a GET with an explicit context (the `noctx` linter requires it)
// and always closes the body — a leaked body leaks a connection.
func get(t *testing.T, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(req)
}

// TestServeShutsDownOnContextCancel is the core lifecycle guarantee: when the
// context is cancelled (Ctrl+C, SIGTERM, Kubernetes) Serve must return nil.
func TestServeShutsDownOnContextCancel(t *testing.T) {
	ln := listenLocal(t)
	srv := New(ln.Addr().String(), Router(logger.Discard(), NewHandlers("test")), fastTimeouts(), logger.Discard())

	ctx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ctx, ln) }()

	// Give the listener a moment to be ready.
	waitForServer(t, ln.Addr().String())

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("Serve returned %v after a clean cancel, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return within 5s of context cancellation")
	}

	// After shutdown the port must refuse connections.
	resp, err := get(t, "http://"+ln.Addr().String()+"/healthz")
	if err == nil {
		_ = resp.Body.Close()
		t.Error("server still answers requests after shutdown")
	}
}

// TestServeDrainsInFlightRequests proves the "graceful" in graceful shutdown:
// a request that is already being handled must be allowed to finish, even
// though we asked the server to stop mid-flight.
//
// This single behaviour is what makes zero-downtime deploys possible.
func TestServeDrainsInFlightRequests(t *testing.T) {
	const handlerDelay = 400 * time.Millisecond

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Keep the health path instant so waitForServer does not itself
		// become a slow request.
		if r.URL.Path == "/healthz" {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}
		select {
		case <-time.After(handlerDelay):
			writeJSON(w, http.StatusOK, map[string]string{"status": "finished"})
		case <-r.Context().Done():
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "aborted"})
		}
	})

	ln := listenLocal(t)
	srv := New(ln.Addr().String(), handler, fastTimeouts(), logger.Discard())

	ctx, cancel := context.WithCancel(t.Context())
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ctx, ln) }()
	waitForServer(t, ln.Addr().String())

	type result struct {
		status int
		err    error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := get(t, "http://"+ln.Addr().String()+"/slow")
		if err != nil {
			resCh <- result{err: err}
			return
		}
		defer resp.Body.Close()
		resCh <- result{status: resp.StatusCode}
	}()

	// Cancel while the handler is still sleeping.
	time.Sleep(handlerDelay / 4)
	cancel()

	select {
	case res := <-resCh:
		if res.err != nil {
			t.Fatalf("in-flight request failed: %v", res.err)
		}
		if res.status != http.StatusOK {
			t.Errorf("in-flight request got status %d, want 200 (it should have been drained)", res.status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request never completed")
	}

	if err := <-serveErr; err != nil {
		t.Errorf("Serve returned %v, want nil", err)
	}
}

// TestServeReportsShutdownTimeout covers the force-close path: if handlers
// ignore their context and outlive the shutdown budget, Serve must give up
// and report an error rather than hang forever.
func TestServeReportsShutdownTimeout(t *testing.T) {
	// A handler that deliberately ignores cancellation.
	stubborn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}
		time.Sleep(2 * time.Second)
		writeJSON(w, http.StatusOK, map[string]string{"status": "too late"})
	})

	ln := listenLocal(t)
	tm := fastTimeouts()
	tm.Shutdown = 100 * time.Millisecond
	srv := New(ln.Addr().String(), stubborn, tm, logger.Discard())

	ctx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ctx, ln) }()
	waitForServer(t, ln.Addr().String())

	go func() {
		resp, err := get(t, "http://"+ln.Addr().String()+"/stuck")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("Serve returned nil despite the shutdown deadline being exceeded, want an error")
		}
		if !strings.Contains(err.Error(), "graceful shutdown failed") {
			t.Errorf("error = %v, want it to mention the failed graceful shutdown", err)
		}
		// The deadline error must be wrapped, not stringified away.
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("errors.Is(err, context.DeadlineExceeded) = false; err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve hung instead of force-closing")
	}
}

// TestRunReportsBindError makes sure a bad address surfaces as a clear error
// instead of a silent hang. Port 99999 is out of range on every platform.
func TestRunReportsBindError(t *testing.T) {
	srv := New("127.0.0.1:99999", Router(logger.Discard(), NewHandlers("test")), fastTimeouts(), logger.Discard())

	err := srv.Run(t.Context())
	if err == nil {
		t.Fatal("Run() with an out-of-range port returned nil, want an error")
	}
	if !strings.Contains(err.Error(), "bind") {
		t.Errorf("error = %v, want it to mention bind", err)
	}
}

// TestNewSetsTimeouts guards against the classic production incident:
// shipping a server with no timeouts.
func TestNewSetsTimeouts(t *testing.T) {
	tm := Timeouts{
		Read:     11 * time.Second,
		Write:    22 * time.Second,
		Idle:     33 * time.Second,
		Shutdown: 44 * time.Second,
	}
	srv := New("127.0.0.1:0", http.NotFoundHandler(), tm, logger.Discard())

	if srv.srv.ReadTimeout != tm.Read {
		t.Errorf("ReadTimeout = %s, want %s", srv.srv.ReadTimeout, tm.Read)
	}
	if srv.srv.ReadHeaderTimeout != tm.Read {
		t.Errorf("ReadHeaderTimeout = %s, want %s", srv.srv.ReadHeaderTimeout, tm.Read)
	}
	if srv.srv.WriteTimeout != tm.Write {
		t.Errorf("WriteTimeout = %s, want %s", srv.srv.WriteTimeout, tm.Write)
	}
	if srv.srv.IdleTimeout != tm.Idle {
		t.Errorf("IdleTimeout = %s, want %s", srv.srv.IdleTimeout, tm.Idle)
	}
	if srv.shutdownTimeout != tm.Shutdown {
		t.Errorf("shutdownTimeout = %s, want %s", srv.shutdownTimeout, tm.Shutdown)
	}
	if srv.srv.ErrorLog == nil {
		t.Error("ErrorLog is nil; net/http errors would go to the default logger")
	}
}

// waitForServer polls the health endpoint until it answers, so tests do not
// race with the listener goroutine.
func waitForServer(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	url := "http://" + addr + "/healthz"
	for time.Now().Before(deadline) {
		resp, err := get(t, url)
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server at %s did not become ready in time", addr)
}
