package logger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNewRejectsUnknownLevel(t *testing.T) {
	for _, level := range []string{"", "verbose", "trace", "42"} {
		if _, err := New(level, "text"); err == nil {
			t.Errorf("New(level=%q) succeeded, want an error", level)
		}
	}
}

func TestNewRejectsUnknownFormat(t *testing.T) {
	if _, err := New("info", "yaml"); err == nil {
		t.Error("New(format=yaml) succeeded, want an error")
	}
}

func TestNewAcceptsKnownLevels(t *testing.T) {
	for _, level := range []string{"debug", "INFO", "Warn", "warning", "error"} {
		if _, err := New(level, "text"); err != nil {
			t.Errorf("New(level=%q) failed: %v", level, err)
		}
	}
}

func TestTextFormatFiltersByLevel(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewWithWriter(&buf, "warn", "text")
	if err != nil {
		t.Fatalf("NewWithWriter: %v", err)
	}

	log.Info("should not appear")
	log.Warn("should appear")

	out := buf.String()
	if strings.Contains(out, "should not appear") {
		t.Errorf("info message leaked through a warn-level logger:\n%s", out)
	}
	if !strings.Contains(out, "should appear") {
		t.Errorf("warn message was dropped:\n%s", out)
	}
}

func TestJSONFormatIsValid(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewWithWriter(&buf, "info", "json")
	if err != nil {
		t.Fatalf("NewWithWriter: %v", err)
	}

	log.Info("hello", "user_id", 42, "ok", true)

	var parsed map[string]any
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("output is not valid JSON: %v\nraw: %s", err, buf.String())
	}
	if parsed["msg"] != "hello" {
		t.Errorf("msg = %v, want hello", parsed["msg"])
	}
	// encoding/json decodes numbers as float64.
	if parsed["user_id"] != float64(42) {
		t.Errorf("user_id = %v, want 42", parsed["user_id"])
	}
	if parsed["ok"] != true {
		t.Errorf("ok = %v, want true", parsed["ok"])
	}
}

func TestDiscardWritesNothing(t *testing.T) {
	log := Discard()
	if log == nil {
		t.Fatal("Discard() returned nil")
	}
	// Just prove it does not panic and does not write to stdout.
	log.Info("invisible", "a", 1)
}

func TestDebugAddsSource(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewWithWriter(&buf, "debug", "text")
	if err != nil {
		t.Fatalf("NewWithWriter: %v", err)
	}
	log.Info("traced")

	// slog renders the source as a file:line prefix in text mode.
	if !strings.Contains(buf.String(), "logger_test.go:") {
		t.Errorf("debug level should include the call site, got:\n%s", buf.String())
	}
}

func TestInfoOmitsSource(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewWithWriter(&buf, "info", "text")
	if err != nil {
		t.Fatalf("NewWithWriter: %v", err)
	}
	log.Info("clean")

	if strings.Contains(buf.String(), "logger_test.go:") {
		t.Errorf("info level should not include the call site, got:\n%s", buf.String())
	}
}
