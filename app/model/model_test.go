package model

import (
	"encoding/json"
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
	original := Goly{ID: 42, Redirect: "https://example.com/long", Goly: "abc123", Clicked: 7, Random: true}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, k := range []string{`"id":`, `"redirect":`, `"goly":`, `"clicked":`, `"random":`} {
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

func TestMigrateCreatesSchema(t *testing.T) {
	conn := openTestDB(t)
	if err := Migrate(conn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if !conn.Migrator().HasTable(&Goly{}) {
		t.Fatal("expected golies table after Migrate")
	}
	for _, col := range []string{"id", "redirect", "goly", "clicked", "random"} {
		if !conn.Migrator().HasColumn(&Goly{}, col) {
			t.Errorf("missing column %q", col)
		}
	}
}

func TestMigrateEnforcesUniqueGoly(t *testing.T) {
	conn := openTestDB(t)
	if err := Migrate(conn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := conn.Create(&Goly{Redirect: "https://example.com/a", Goly: "dup"}).Error; err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if err := conn.Create(&Goly{Redirect: "https://example.com/b", Goly: "dup"}).Error; err == nil {
		t.Fatal("expected unique-constraint violation, got nil")
	}
}

func TestOpenReturnsErrorOnBadDSN(t *testing.T) {
	if _, err := Open("host=. port=0 user= password= dbname= sslmode=disable connect_timeout=1"); err == nil {
		t.Fatal("expected Open to return error for unreachable DSN")
	}
}
