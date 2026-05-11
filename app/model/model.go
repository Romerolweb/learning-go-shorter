// Package model holds the domain types persisted by the service and a thin
// helper to open a database connection. It deliberately does NOT hold a
// package-level *gorm.DB: the handle flows by dependency injection so tests
// can swap it for an in-memory SQLite connection without globals.
package model

import (
	"fmt"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Goly is a single short-link record. The `goly` column carries the public
// short code and is uniquely indexed so collisions become explicit insert
// errors rather than silent overwrites.
type Goly struct {
	ID       uint64 `json:"id" gorm:"primaryKey"`
	Redirect string `json:"redirect"`
	Goly     string `json:"goly" gorm:"uniqueIndex;not null"`
	Clicked  uint64 `json:"clicked"`
	Random   bool   `json:"random"`
}

// Open opens a Postgres connection and runs the schema migration. It returns
// the *gorm.DB so callers (typically main) can pass it on to the store.
func Open(dsn string) (*gorm.DB, error) {
	conn, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	if err := Migrate(conn); err != nil {
		return nil, err
	}
	return conn, nil
}

// Migrate runs AutoMigrate for every type owned by the model package. It is
// exported so tests can run it against an in-memory SQLite handle.
func Migrate(conn *gorm.DB) error {
	if err := conn.AutoMigrate(&Goly{}); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	return nil
}
