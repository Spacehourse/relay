package config

import (
	"testing"
	"time"
)

// clearEnv blanks every variable Load() reads so tests do not depend on
// whatever happens to be set in the developer's shell or in CI.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range EnvKeys() {
		t.Setenv(k, "")
	}
}

func TestLoadUsesDefaults(t *testing.T) {
	clearEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.Env != "local" {
		t.Errorf("Env = %q, want %q", cfg.Env, "local")
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
	if got, want := cfg.Addr(), "127.0.0.1:8080"; got != want {
		t.Errorf("Addr() = %q, want %q", got, want)
	}
	if cfg.HTTPReadTimeout != 15*time.Second {
		t.Errorf("HTTPReadTimeout = %s, want 15s", cfg.HTTPReadTimeout)
	}
	if cfg.IsProd() {
		t.Error("IsProd() = true for APP_ENV=local")
	}
}

func TestLoadReadsEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "prod")
	t.Setenv("APP_HOST", "0.0.0.0")
	t.Setenv("APP_PORT", "9090")
	t.Setenv("LOG_LEVEL", "warn")
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("HTTP_READ_TIMEOUT", "3s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned unexpected error: %v", err)
	}

	if cfg.Env != "prod" || !cfg.IsProd() {
		t.Errorf("Env = %q, IsProd() = %v; want prod/true", cfg.Env, cfg.IsProd())
	}
	if got, want := cfg.Addr(), "0.0.0.0:9090"; got != want {
		t.Errorf("Addr() = %q, want %q", got, want)
	}
	if cfg.LogLevel != "warn" || cfg.LogFormat != "json" {
		t.Errorf("log settings = %q/%q, want warn/json", cfg.LogLevel, cfg.LogFormat)
	}
	if cfg.HTTPReadTimeout != 3*time.Second {
		t.Errorf("HTTPReadTimeout = %s, want 3s", cfg.HTTPReadTimeout)
	}
}

// TestLoadRejectsBadInput is a table test — the standard Go way to cover many
// inputs with one function. You will write a lot of these.
func TestLoadRejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"unknown env", map[string]string{"APP_ENV": "banana"}},
		{"port zero", map[string]string{"APP_PORT": "0"}},
		{"port too big", map[string]string{"APP_PORT": "99999"}},
		{"port not a number", map[string]string{"APP_PORT": "eighty"}},
		{"port negative", map[string]string{"APP_PORT": "-1"}},
		{"bad duration", map[string]string{"HTTP_READ_TIMEOUT": "soon"}},
		{"bare number duration", map[string]string{"HTTP_WRITE_TIMEOUT": "30"}},
		{"negative shutdown", map[string]string{"HTTP_SHUTDOWN_TIMEOUT": "-5s"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			cfg, err := Load()
			if err == nil {
				t.Fatalf("Load() succeeded with %+v, got cfg %+v; want an error", tt.env, cfg)
			}
			if cfg != (Config{}) {
				t.Errorf("Load() returned a non-zero Config alongside the error: %+v", cfg)
			}
		})
	}
}

func TestEnvKeysIsACopy(t *testing.T) {
	keys := EnvKeys()
	keys[0] = "MUTATED"
	if EnvKeys()[0] == "MUTATED" {
		t.Error("EnvKeys() exposes the internal slice; callers can mutate it")
	}
}

func TestCurrentEnvHidesSecrets(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_PORT", "8081")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost/db")

	got := CurrentEnv()
	if got["APP_PORT"] != "8081" {
		t.Errorf("CurrentEnv()[APP_PORT] = %q, want 8081", got["APP_PORT"])
	}
	if _, ok := got["DATABASE_URL"]; ok {
		t.Error("CurrentEnv() leaked a secret key")
	}
}
