package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	conn, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}
	return conn
}

func TestGolyJSONRoundTrip(t *testing.T) {
	original := Goly{
		ID:       42,
		Redirect: "https://example.com/long/url",
		Goly:     "abc123",
		Clicked:  7,
		Random:   true,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Verify exact JSON key contract — the HTTP layer will depend on these.
	wantKeys := []string{`"id":`, `"redirect":`, `"goly":`, `"clicked":`, `"random":`}
	for _, k := range wantKeys {
		if !strings.Contains(string(data), k) {
			t.Errorf("marshalled JSON missing key %s: %s", k, data)
		}
	}

	var decoded Goly
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("round-trip mismatch:\n got  %+v\n want %+v", decoded, original)
	}
}

func TestSetupWithDBMigratesSchema(t *testing.T) {
	conn := openTestDB(t)
	if err := setupWithDB(conn); err != nil {
		t.Fatalf("setupWithDB: %v", err)
	}

	if !conn.Migrator().HasTable(&Goly{}) {
		t.Fatal("expected golies table to exist after migration")
	}

	for _, col := range []string{"id", "redirect", "goly", "clicked", "random"} {
		if !conn.Migrator().HasColumn(&Goly{}, col) {
			t.Errorf("expected column %q on golies table", col)
		}
	}
}

func TestSetupWithDBPersistsAndEnforcesUniqueGoly(t *testing.T) {
	conn := openTestDB(t)
	if err := setupWithDB(conn); err != nil {
		t.Fatalf("setupWithDB: %v", err)
	}

	if err := db.Create(&Goly{Redirect: "https://example.com/a", Goly: "dup"}).Error; err != nil {
		t.Fatalf("first insert: %v", err)
	}
	err := db.Create(&Goly{Redirect: "https://example.com/b", Goly: "dup"}).Error
	if err == nil {
		t.Fatal("expected unique-constraint violation on duplicate Goly, got nil")
	}
}

func TestSetupReturnsErrorOnBadDSN(t *testing.T) {
	// Postgres driver should fail fast on a malformed DSN; we want the error
	// surfaced rather than swallowed like the old implementation did.
	if err := Setup("host=. port=0 user= password= dbname= sslmode=disable connect_timeout=1"); err == nil {
		t.Fatal("expected Setup to return error for unreachable DSN, got nil")
	}
}

func TestDSNFromEnvSuccess(t *testing.T) {
	t.Setenv("PGHOST", "h")
	t.Setenv("PGPORT", "5432")
	t.Setenv("PGUSER", "u")
	t.Setenv("PGPASSWORD", "p")
	t.Setenv("PGDATABASE", "d")

	dsn, err := DSNFromEnv()
	if err != nil {
		t.Fatalf("DSNFromEnv: %v", err)
	}
	want := "host=h port=5432 user=u password=p dbname=d sslmode=disable"
	if dsn != want {
		t.Errorf("DSN mismatch:\n got  %q\n want %q", dsn, want)
	}
}

func TestDSNFromEnvMissingVars(t *testing.T) {
	for _, v := range []string{"PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE"} {
		os.Unsetenv(v)
	}
	t.Setenv("PGHOST", "h")
	t.Setenv("PGUSER", "u")

	_, err := DSNFromEnv()
	if err == nil {
		t.Fatal("expected error when required env vars are missing")
	}
	for _, want := range []string{"PGPORT", "PGPASSWORD", "PGDATABASE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention missing var %q, got: %v", want, err)
		}
	}
}

func TestLogMigrationErrorWritesMessage(t *testing.T) {
	var buf bytes.Buffer
	if err := LogMigrationError(&buf, errors.New("boom")); err != nil {
		t.Fatalf("LogMigrationError: %v", err)
	}
	if got := buf.String(); got != "boom\n" {
		t.Errorf("buffer = %q, want %q", got, "boom\n")
	}
}

func TestLogMigrationErrorNilIsNoop(t *testing.T) {
	var buf bytes.Buffer
	if err := LogMigrationError(&buf, nil); err != nil {
		t.Fatalf("LogMigrationError(nil): %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("expected empty buffer for nil error, got %q", buf.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

func TestLogMigrationErrorPropagatesWriteFailure(t *testing.T) {
	err := LogMigrationError(failingWriter{}, errors.New("boom"))
	if !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("expected io.ErrShortWrite, got %v", err)
	}
}
