// Package logger builds the application-wide *slog.Logger.
//
// We use the standard library's log/slog (Go 1.21+) instead of zap or
// zerolog: it is structured, fast enough, dependency-free and is what new
// Go codebases reach for in 2026.
package logger

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// New returns a *slog.Logger writing to stdout.
//
// level:  debug | info | warn | error
// format: text (readable locally) | json (parseable by Loki, Datadog, ELK)
//
// Errors are returned rather than defaulted: a typo in LOG_LEVEL should stop
// the process, not quietly run at the wrong verbosity.
func New(level, format string) (*slog.Logger, error) {
	lvl, err := parseLevel(level)
	if err != nil {
		return nil, err
	}
	return newLogger(os.Stdout, lvl, format)
}

// NewWithWriter is New with an injectable destination — used by tests so they
// can capture log output instead of polluting the test log.
func NewWithWriter(w io.Writer, level, format string) (*slog.Logger, error) {
	lvl, err := parseLevel(level)
	if err != nil {
		return nil, err
	}
	return newLogger(w, lvl, format)
}

// Discard returns a logger that throws everything away.
func Discard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newLogger(w io.Writer, lvl slog.Level, format string) (*slog.Logger, error) {
	opts := &slog.HandlerOptions{
		Level: lvl,
		// Log the file:line of the call site only in debug — it is useful
		// while developing and pure noise (plus a real cost) in production.
		AddSource: lvl <= slog.LevelDebug,
	}

	var h slog.Handler
	switch strings.ToLower(format) {
	case "json":
		h = slog.NewJSONHandler(w, opts)
	case "text":
		h = slog.NewTextHandler(w, opts)
	default:
		return nil, fmt.Errorf("unknown LOG_FORMAT %q: want text or json", format)
	}
	return slog.New(h), nil
}

func parseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unknown LOG_LEVEL %q: want debug|info|warn|error", s)
	}
}
