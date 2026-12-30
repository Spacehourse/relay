package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// getenv returns the value of key, or fallback when the variable is unset
// or empty. An empty value counts as "not set" so that .env files with
// trailing blanks do not silently override defaults.
func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// getenvInt parses key as an integer. A malformed value is an error, not a
// silent fallback — a typo like APP_PORT=80a0 must not start a server on a
// port nobody expects.
func getenvInt(key string, fallback int) (int, error) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a valid integer", key, v)
	}
	return n, nil
}

// getenvDuration parses key with time.ParseDuration, so values look like
// "500ms", "3s", "2m30s". A bare number is rejected on purpose.
func getenvDuration(key string, fallback time.Duration) (time.Duration, error) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a valid duration (try 500ms, 3s, 2m): %w", key, v, err)
	}
	return d, nil
}
