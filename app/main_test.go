package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunReturnsConfigErrorWhenEnvMissing(t *testing.T) {
	for _, v := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE"} {
		t.Setenv(v, "")
	}

	err := run()
	if err == nil {
		t.Fatal("expected run() to return error when env is empty, got nil")
	}
	if !strings.Contains(err.Error(), "config:") {
		t.Errorf("expected wrapped config error, got: %v", err)
	}
}

func TestRunReturnsSetupErrorAndWritesErrorLog(t *testing.T) {
	t.Setenv("PGHOST", "127.0.0.1")
	t.Setenv("PGPORT", "1")
	t.Setenv("PGUSER", "u")
	t.Setenv("PGPASSWORD", "p")
	t.Setenv("PGDATABASE", "d")

	// chdir to a temp dir so the fallback error.log lands somewhere we can
	// inspect and won't pollute the repo. t.Chdir would be cleaner but
	// requires Go 1.24+ while go.mod targets 1.20.
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })

	err = run()
	if err == nil {
		t.Fatal("expected run() to return error for unreachable DSN, got nil")
	}
	if !strings.Contains(err.Error(), "setup:") {
		t.Errorf("expected wrapped setup error, got: %v", err)
	}

	contents, readErr := os.ReadFile(filepath.Join(dir, "error.log"))
	if readErr != nil {
		t.Fatalf("expected error.log to be created, read error: %v", readErr)
	}
	if len(contents) == 0 {
		t.Error("error.log is empty; expected the setup error to be appended")
	}
}
