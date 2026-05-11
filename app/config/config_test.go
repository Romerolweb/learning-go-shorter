package config

import (
	"net/url"
	"strings"
	"testing"
)

func setPG(t *testing.T) {
	t.Helper()
	t.Setenv("PGHOST", "h")
	t.Setenv("PGPORT", "5432")
	t.Setenv("PGUSER", "u")
	t.Setenv("PGPASSWORD", "p")
	t.Setenv("PGDATABASE", "d")
}

func TestLoadSuccess(t *testing.T) {
	setPG(t)
	t.Setenv("JWT_SECRET", strings.Repeat("k", 32))
	t.Setenv("LISTEN_ADDR", ":9090")
	t.Setenv("BASE_URL", "https://goly.example/")
	t.Setenv("JWT_ISSUER", "issuer.example")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != ":9090" {
		t.Errorf("Listen = %q, want :9090", cfg.Listen)
	}
	if cfg.BaseURL != "https://goly.example" {
		t.Errorf("BaseURL = %q, want https://goly.example (trailing slash trimmed)", cfg.BaseURL)
	}
	if cfg.JWTIssuer != "issuer.example" {
		t.Errorf("JWTIssuer = %q", cfg.JWTIssuer)
	}
	// URL-style DSN includes the dbname as the URL path and sslmode in the
	// query string; this asserts both without pinning the full string.
	if !strings.HasPrefix(cfg.DSN, "postgres://") {
		t.Errorf("DSN missing postgres:// prefix: %q", cfg.DSN)
	}
	if !strings.Contains(cfg.DSN, "/d?") {
		t.Errorf("DSN missing dbname path: %q", cfg.DSN)
	}
	if !strings.Contains(cfg.DSN, "sslmode=disable") {
		t.Errorf("DSN missing sslmode=disable: %q", cfg.DSN)
	}
}

func TestLoadEscapesPasswordSpecialChars(t *testing.T) {
	setPG(t)
	// Password with characters that would break a keyword/value DSN
	// (spaces, quotes, backslashes, equals signs).
	t.Setenv("PGPASSWORD", `p@ss "wo rd"\=`)
	t.Setenv("JWT_SECRET", strings.Repeat("k", 32))

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// The raw password must not appear unescaped in the DSN.
	if strings.Contains(cfg.DSN, `p@ss "wo rd"\=`) {
		t.Errorf("DSN contains unescaped password: %q", cfg.DSN)
	}
	// And it must round-trip back through url.Parse.
	u, err := url.Parse(cfg.DSN)
	if err != nil {
		t.Fatalf("DSN is not a valid URL: %v (%q)", err, cfg.DSN)
	}
	gotPass, _ := u.User.Password()
	if gotPass != `p@ss "wo rd"\=` {
		t.Errorf("password round-trip: got %q", gotPass)
	}
}

func TestLoadDefaults(t *testing.T) {
	setPG(t)
	t.Setenv("JWT_SECRET", strings.Repeat("k", 32))
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("BASE_URL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Errorf("Listen default = %q, want :8080", cfg.Listen)
	}
	if cfg.BaseURL != "http://localhost:8080" {
		t.Errorf("BaseURL default = %q", cfg.BaseURL)
	}
}

func TestLoadReportsAllMissingAtOnce(t *testing.T) {
	for _, v := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "JWT_SECRET"} {
		t.Setenv(v, "")
	}
	_, err := Load()
	if err == nil {
		t.Fatal("expected error when all required env vars are empty")
	}
	for _, want := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "JWT_SECRET"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %q, got: %v", want, err)
		}
	}
}

func TestLoadRejectsShortJWTSecret(t *testing.T) {
	setPG(t)
	t.Setenv("JWT_SECRET", "too-short")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET must be at least 32 bytes") {
		t.Errorf("expected short-secret error, got: %v", err)
	}
}
