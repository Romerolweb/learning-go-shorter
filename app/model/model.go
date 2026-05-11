package model

import (
	"fmt"
	"io"
	"os"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var db *gorm.DB

type Goly struct {
	ID       uint64 `json:"id" gorm:"primaryKey"`
	Redirect string `json:"redirect"`
	Goly     string `json:"goly" gorm:"unique;not null"`
	Clicked  uint64 `json:"clicked"`
	Random   bool   `json:"random"`
}

// DSNFromEnv builds a Postgres DSN from the standard PG* environment
// variables. It returns an error if any required variable is missing so
// credentials never need to live in source.
func DSNFromEnv() (string, error) {
	host := os.Getenv("PGHOST")
	port := os.Getenv("PGPORT")
	user := os.Getenv("PGUSER")
	password := os.Getenv("PGPASSWORD")
	dbname := os.Getenv("PGDATABASE")

	missing := []string{}
	for k, v := range map[string]string{
		"PGHOST": host, "PGPORT": port, "PGUSER": user,
		"PGPASSWORD": password, "PGDATABASE": dbname,
	} {
		if v == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("missing required environment variables: %v", missing)
	}

	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		host, port, user, password, dbname,
	), nil
}

// Setup opens a Postgres connection using the given DSN, stores it in the
// package-level db, and runs AutoMigrate for the Goly model.
func Setup(dsn string) error {
	conn, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	return setupWithDB(conn)
}

// setupWithDB wires an already-open *gorm.DB into the package and runs the
// migration. Splitting this out keeps Setup testable without a real Postgres
// server: tests can call it with an in-memory SQLite handle.
func setupWithDB(conn *gorm.DB) error {
	db = conn
	if err := db.AutoMigrate(&Goly{}); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	return nil
}

// LogMigrationError appends err to w, returning any write failure. Extracted
// from the old Setup so the logging path is exercisable in tests and no longer
// panics on a missing log file.
func LogMigrationError(w io.Writer, err error) error {
	if err == nil {
		return nil
	}
	_, werr := fmt.Fprintln(w, err.Error())
	return werr
}
