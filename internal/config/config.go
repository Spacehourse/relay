// Package config loads application settings from environment variables.
//
// Design rules we follow from day one:
//
//  1. Everything configurable lives in ONE struct. No package-level globals.
//  2. Defaults are safe for local development; production values come from env.
//  3. Load() validates and returns an error — the process must never start
//     with a half-valid configuration.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
)

// Config holds all runtime settings for the Relay service.
type Config struct {
	// Env is the deployment stage: local, staging or prod.
	Env string
	// Host is the network interface to bind. 127.0.0.1 = only this machine,
	// 0.0.0.0 = all interfaces (needed inside Docker).
	Host string
	// Port is the TCP port to listen on.
	Port int

	// LogLevel is one of debug, info, warn, error.
	LogLevel string
	// LogFormat is one of text (human) or json (machine / log aggregation).
	LogFormat string

	// HTTP server timeouts. Never run a public server without them — a slow
	// client can otherwise hold a goroutine and a connection forever.
	HTTPReadTimeout     time.Duration
	HTTPWriteTimeout    time.Duration
	HTTPIdleTimeout     time.Duration
	HTTPShutdownTimeout time.Duration
}

// Load reads the environment and returns a validated Config.
func Load() (Config, error) {
	var (
		cfg Config
		err error
	)

	cfg.Env = getenv("APP_ENV", "local")
	cfg.Host = getenv("APP_HOST", "127.0.0.1")
	cfg.LogLevel = getenv("LOG_LEVEL", "debug")
	cfg.LogFormat = getenv("LOG_FORMAT", "text")

	if cfg.Port, err = getenvInt("APP_PORT", 8080); err != nil {
		return Config{}, err
	}
	if cfg.HTTPReadTimeout, err = getenvDuration("HTTP_READ_TIMEOUT", 15*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.HTTPWriteTimeout, err = getenvDuration("HTTP_WRITE_TIMEOUT", 30*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.HTTPIdleTimeout, err = getenvDuration("HTTP_IDLE_TIMEOUT", 60*time.Second); err != nil {
		return Config{}, err
	}
	if cfg.HTTPShutdownTimeout, err = getenvDuration("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return Config{}, err
	}

	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// Addr returns the "host:port" pair that net/http expects.
func (c Config) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// IsProd reports whether the service runs in production mode.
func (c Config) IsProd() bool { return c.Env == "prod" }

func (c Config) validate() error {
	switch c.Env {
	case "local", "staging", "prod":
	default:
		return fmt.Errorf("APP_ENV must be one of local|staging|prod, got %q", c.Env)
	}

	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("APP_PORT must be in range 1..65535, got %d", c.Port)
	}

	if c.HTTPReadTimeout <= 0 || c.HTTPWriteTimeout <= 0 || c.HTTPIdleTimeout <= 0 {
		return errors.New("HTTP timeouts must be positive durations")
	}
	if c.HTTPShutdownTimeout <= 0 {
		return errors.New("HTTP_SHUTDOWN_TIMEOUT must be a positive duration")
	}
	return nil
}

// envKeys lists every variable Load() understands. Used by Dump() and by
// .env.example generation, so the docs cannot drift away from the code.
var envKeys = []string{
	"APP_ENV",
	"APP_HOST",
	"APP_PORT",
	"LOG_LEVEL",
	"LOG_FORMAT",
	"HTTP_READ_TIMEOUT",
	"HTTP_WRITE_TIMEOUT",
	"HTTP_IDLE_TIMEOUT",
	"HTTP_SHUTDOWN_TIMEOUT",
}

// EnvKeys exposes the known environment variable names.
func EnvKeys() []string {
	out := make([]string, len(envKeys))
	copy(out, envKeys)
	return out
}

// isSecret reports whether a key holds a credential that must never be logged.
// Nothing is secret yet, but the guard is here before we add DATABASE_URL.
func isSecret(key string) bool {
	switch key {
	case "DATABASE_URL", "REDIS_URL", "SIGNING_SECRET", "JWT_SECRET":
		return true
	default:
		return false
	}
}

// LogAttrs converts the config into slog key-value pairs, masking secrets.
// Handy for a single "effective configuration" line at startup.
func (c Config) LogAttrs() []any {
	return []any{
		"env", c.Env,
		"addr", c.Addr(),
		"log_level", c.LogLevel,
		"log_format", c.LogFormat,
		"http_read_timeout", c.HTTPReadTimeout.String(),
		"http_write_timeout", c.HTTPWriteTimeout.String(),
		"http_shutdown_timeout", c.HTTPShutdownTimeout.String(),
	}
}

// CurrentEnv reports which known env vars are actually set. Used in tests.
func CurrentEnv() map[string]string {
	out := make(map[string]string, len(envKeys))
	for _, k := range envKeys {
		if v, ok := os.LookupEnv(k); ok && v != "" && !isSecret(k) {
			out[k] = v
		}
	}
	return out
}
