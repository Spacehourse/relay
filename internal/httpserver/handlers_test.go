package httpserver

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestRouter builds the real router (middleware included) with logs
// captured into a buffer so a test can assert on them.
func newTestRouter(t *testing.T) (http.Handler, *strings.Builder) {
	t.Helper()
	var buf strings.Builder
	log := slog.New(slog.NewTextHandler(&buf, nil))
	return Router(log, NewHandlers("test")), &buf
}

// do is a tiny helper around httptest: one call, one response.
//
// We use NewRequestWithContext + t.Context() (Go 1.24+) rather than the older
// NewRequest: golangci-lint's `noctx` flags context-less requests, and more
// importantly the test's context is cancelled automatically if the test times
// out or calls t.Fatal, so a handler blocked on ctx.Done() cannot hang CI.
func do(t *testing.T, h http.Handler, method, target string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("response body is not valid JSON: %v\nbody: %s", err, rec.Body.String())
	}
	return out
}

func TestHealthReturnsOK(t *testing.T) {
	h, _ := newTestRouter(t)

	rec := do(t, h, http.MethodGet, "/healthz", nil)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got, want := rec.Header().Get("Content-Type"), "application/json; charset=utf-8"; got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
	if body := decode(t, rec); body["status"] != "ok" {
		t.Errorf("body = %v, want status=ok", body)
	}
}

func TestRequestIDIsGeneratedAndEchoed(t *testing.T) {
	h, _ := newTestRouter(t)

	rec := do(t, h, http.MethodGet, "/healthz", nil)
	id := rec.Header().Get("X-Request-Id")
	if len(id) != 32 {
		t.Errorf("X-Request-Id = %q (len %d), want 32 hex chars", id, len(id))
	}
	if !isHex(id) {
		t.Errorf("X-Request-Id %q is not hexadecimal", id)
	}
}

func TestRequestIDIsReusedWhenProvided(t *testing.T) {
	h, _ := newTestRouter(t)

	const sent = "trace-me-please"
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", sent)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Request-Id"); got != sent {
		t.Errorf("X-Request-Id = %q, want the client-provided %q", got, sent)
	}
}

// TestWrongMethodGives405 proves we get REST semantics for free from the
// Go 1.22+ ServeMux: the path exists, the method does not.
func TestWrongMethodGives405(t *testing.T) {
	h, _ := newTestRouter(t)

	rec := do(t, h, http.MethodPost, "/healthz", nil)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestUnknownPathGives404(t *testing.T) {
	h, _ := newTestRouter(t)

	rec := do(t, h, http.MethodGet, "/api/v1/nope", nil)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestInfoReportsVersion(t *testing.T) {
	h, _ := newTestRouter(t)

	rec := do(t, h, http.MethodGet, "/api/v1/info", nil)

	body := decode(t, rec)
	if body["service"] != "relay" {
		t.Errorf("service = %v, want relay", body["service"])
	}
	if body["version"] != "test" {
		t.Errorf("version = %v, want test", body["version"])
	}
	if body["go_version"] == nil {
		t.Error("go_version is missing")
	}
}

func TestSecurityHeadersArePresent(t *testing.T) {
	h, _ := newTestRouter(t)

	rec := do(t, h, http.MethodGet, "/healthz", nil)

	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestAccessLogRecordsRequest(t *testing.T) {
	h, logs := newTestRouter(t)

	do(t, h, http.MethodGet, "/healthz", nil)

	out := logs.String()
	for _, want := range []string{"msg=request", "path=/healthz", "status=200", "request_id="} {
		if !strings.Contains(out, want) {
			t.Errorf("access log is missing %q\ngot: %s", want, out)
		}
	}
}

// TestRecovererCatchesPanic is the most important test in this file: it proves
// a bug in one handler cannot take the whole service down.
func TestRecovererCatchesPanic(t *testing.T) {
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))

	panicHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})

	// Build a mini-chain identical to the real one.
	var h http.Handler = panicHandler
	h = Recoverer(log)(h)
	h = AccessLog(log)(h)
	h = RequestID(h)

	rec := do(t, h, http.MethodGet, "/explode", nil)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if !strings.Contains(rec.Body.String(), "internal server error") {
		t.Errorf("body = %q, want a generic error message", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "panic recovered") {
		t.Errorf("panic was not logged\nlogs: %s", logs.String())
	}
	// The stack trace must be logged too, otherwise the entry is useless.
	if !strings.Contains(logs.String(), "boom") {
		t.Errorf("panic value was not logged\nlogs: %s", logs.String())
	}
}

func TestResponseWriterUnwrap(t *testing.T) {
	inner := httptest.NewRecorder()
	rw := &responseWriter{ResponseWriter: inner, status: http.StatusOK}

	rw.WriteHeader(http.StatusTeapot)
	n, err := rw.Write([]byte("hello"))
	if err != nil {
		t.Fatalf("Write() error: %v", err)
	}

	if rw.status != http.StatusTeapot {
		t.Errorf("status = %d, want %d", rw.status, http.StatusTeapot)
	}
	if rw.bytes != n || n != 5 {
		t.Errorf("bytes = %d, n = %d, want 5", rw.bytes, n)
	}
	if http.NewResponseController(rw).Flush() != nil {
		// Flush support is optional; we only assert Unwrap does not panic.
		_ = inner
	}
	if rw.Unwrap() == nil {
		t.Error("Unwrap() returned nil")
	}
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
