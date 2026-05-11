package main

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestRunReturnsConfigErrorWhenEnvMissing(t *testing.T) {
	for _, v := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE", "JWT_SECRET"} {
		t.Setenv(v, "")
	}
	err := run(context.Background(), io.Discard)
	if err == nil {
		t.Fatal("expected config error when env is empty")
	}
	if !strings.Contains(err.Error(), "config:") {
		t.Errorf("expected wrapped config error, got: %v", err)
	}
}

func TestRunReturnsDBErrorWhenUnreachable(t *testing.T) {
	t.Setenv("PGHOST", "127.0.0.1")
	t.Setenv("PGPORT", "1")
	t.Setenv("PGUSER", "u")
	t.Setenv("PGPASSWORD", "p")
	t.Setenv("PGDATABASE", "d")
	t.Setenv("JWT_SECRET", strings.Repeat("k", 32))

	err := run(context.Background(), io.Discard)
	if err == nil {
		t.Fatal("expected db error when Postgres is unreachable")
	}
	if !strings.Contains(err.Error(), "db:") {
		t.Errorf("expected wrapped db error, got: %v", err)
	}
}
