// Package config loads runtime configuration from environment variables.
// Everything the service needs to run lives here, so the rest of the
// codebase never reads os.Getenv directly.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

type Config struct {
	// Listen is the address for the HTTP server, e.g. ":8080".
	Listen string

	// DSN is the Postgres connection string. Built from PG* env vars so
	// secrets never live in source.
	DSN string

	// JWTSecret is the HS256 signing secret. Must be at least 32 bytes.
	JWTSecret []byte

	// JWTIssuer, if non-empty, is asserted against the `iss` claim.
	JWTIssuer string

	// BaseURL is used when rendering short links back to clients,
	// e.g. "https://goly.example/abc123".
	BaseURL string

	// ShutdownTimeout caps how long graceful shutdown waits for in-flight
	// requests to finish.
	ShutdownTimeout time.Duration
}

// Load reads configuration from environment variables, returning an error
// that names every missing required key at once so operators don't fix
// them one-at-a-time.
func Load() (Config, error) {
	cfg := Config{
		Listen:          getenvDefault("LISTEN_ADDR", ":8080"),
		BaseURL:         strings.TrimRight(getenvDefault("BASE_URL", "http://localhost:8080"), "/"),
		JWTIssuer:       os.Getenv("JWT_ISSUER"),
		ShutdownTimeout: 15 * time.Second,
	}

	dsn, dsnErr := buildDSN()

	secret := os.Getenv("JWT_SECRET")
	var secretErr error
	switch {
	case secret == "":
		secretErr = errors.New("JWT_SECRET is required")
	case len(secret) < 32:
		secretErr = fmt.Errorf("JWT_SECRET must be at least 32 bytes, got %d", len(secret))
	default:
		cfg.JWTSecret = []byte(secret)
	}

	if dsnErr != nil || secretErr != nil {
		return Config{}, errors.Join(dsnErr, secretErr)
	}
	cfg.DSN = dsn
	return cfg, nil
}

// buildDSN constructs a URL-style DSN (postgres://...) so values that may
// contain spaces, quotes, or other libpq-special characters in passwords or
// hostnames are escaped by net/url instead of breaking the keyword/value
// parser pgx falls back to.
func buildDSN() (string, error) {
	keys := []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE"}
	vals := make(map[string]string, len(keys))
	var missing []string
	for _, k := range keys {
		v := os.Getenv(k)
		if v == "" {
			missing = append(missing, k)
			continue
		}
		vals[k] = v
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("missing required env vars: %s", strings.Join(missing, ", "))
	}

	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(vals["PGUSER"], vals["PGPASSWORD"]),
		Host:   vals["PGHOST"] + ":" + vals["PGPORT"],
		Path:   "/" + vals["PGDATABASE"],
	}
	q := u.Query()
	q.Set("sslmode", getenvDefault("PGSSLMODE", "disable"))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func getenvDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
