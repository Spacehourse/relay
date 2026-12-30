package httpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"
)

// ctxKey is a private type so no other package can collide with our keys.
// This is the idiomatic way to avoid the "any" key space of context.WithValue.
type ctxKey string

const requestIDKey ctxKey = "request_id"

// RequestIDFromContext returns the id assigned by the RequestID middleware,
// or "" if there is none. Every log line for a request should carry it — it
// is how you find one user's journey among millions of lines.
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// WithRequestID returns a context carrying the given request id.
// Use it when you spawn background work (a delivery attempt, a queue task)
// that must stay correlated with the request that created it.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestID reuses the caller's X-Request-Id header or generates a new one,
// echoes it back in the response, and stores it in the request context.
//
// Echoing it back matters: when a user reports "my webhook failed", they can
// give you the id from the response header and you can grep the whole
// pipeline for it.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = newID()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}

// Recoverer converts a panic inside a handler into a 500 response.
//
// net/http already recovers per-connection, but it closes the connection and
// prints an ugly stack dump to stderr. Doing it ourselves keeps the process
// alive, keeps the connection reusable, and — most importantly — lets us log
// the panic with the request id attached.
func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				log.Error("panic recovered",
					"request_id", RequestIDFromContext(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				// The handler may have already written bytes; if the header
				// is not sent yet this produces a clean 500.
				http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// AccessLog emits one structured line per request.
//
// Note where it sits in the chain (see Router): inside RequestID so the id is
// available, but outside Recoverer so that recovered panics still get logged
// with their 500 status.
func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := &responseWriter{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(rw, r)

			attrs := []any{
				"request_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", rw.status,
				"bytes", rw.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
			}
			// Warn instead of Info for server errors so they are easy to
			// alert on without parsing the message.
			if rw.status >= http.StatusInternalServerError {
				log.Warn("request", attrs...)
				return
			}
			log.Info("request", attrs...)
		})
	}
}

// SecurityHeaders adds a minimal set of defensive headers. Relay is an API,
// not a website, so we tell browsers not to try to render anything.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// responseWriter captures the status code and body size for logging.
// net/http does not expose either after the fact, so we wrap.
type responseWriter struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (w *responseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		// Implicit 200 on first Write.
		w.wroteHeader = true
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController and feature-detection helpers
// (Flusher, Hijacker) reach the original ResponseWriter.
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// newID returns 32 hex chars from crypto/rand. Not a UUID on purpose — we do
// not need the format, and this avoids a dependency.
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand practically never fails; if it does the process is in
		// trouble anyway. Fall back to a timestamp so we still log something.
		return "rand-failed-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}
