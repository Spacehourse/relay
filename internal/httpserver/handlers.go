package httpserver

import (
	"encoding/json"
	"net/http"
	"runtime"
	"time"
)

// Handlers groups HTTP handlers together with the dependencies they need.
//
// This is a struct with methods rather than a set of free functions on
// purpose: in Phase 2 we will give it a repository, and every handler will
// already have access to it without any rewiring.
type Handlers struct {
	startedAt time.Time
	version   string
}

// NewHandlers builds the handler set.
func NewHandlers(version string) *Handlers {
	return &Handlers{startedAt: time.Now(), version: version}
}

// Health is the liveness probe. It must be cheap and must NOT touch the
// database: if Postgres is down we want to stop sending traffic (readiness),
// not restart every pod in a loop and make things worse.
func (h *Handlers) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Ready is the readiness probe. Phase 2 will ping Postgres and Redis here.
func (h *Handlers) Ready(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// Info returns build and runtime metadata. Useful for confirming which
// version is actually deployed — you will use this more than you expect.
func (h *Handlers) Info(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service":    "relay",
		"version":    h.version,
		"uptime":     time.Since(h.startedAt).Truncate(time.Second).String(),
		"go_version": runtime.Version(),
	})
}

// writeJSON serialises v and sends it with the given status code.
//
// The encode error is intentionally discarded: if it happens we have already
// written the status line, so the only thing left to do is let net/http close
// the connection. Panicking or returning an error here would be worse.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
