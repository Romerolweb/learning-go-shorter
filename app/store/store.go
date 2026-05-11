// Package store is the data-access layer for Goly records. Handlers depend
// on the Store interface, not on *gorm.DB, so they can be tested with an
// in-memory fake and the ORM choice stays swappable.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"go-shorter/model"
)

// ErrNotFound is returned by Get and IncrementClicks when no row matches.
// Callers map this to HTTP 404.
var ErrNotFound = errors.New("store: not found")

// ErrConflict is returned by Create when the code is already taken.
// Callers map this to HTTP 409 and (for random codes) retry.
var ErrConflict = errors.New("store: code already exists")

// Store is the narrow interface handlers depend on.
type Store interface {
	Create(ctx context.Context, g *model.Goly) error
	Get(ctx context.Context, code string) (*model.Goly, error)
	IncrementClicks(ctx context.Context, code string) error
	Delete(ctx context.Context, code string) error
}

// GormStore is the production implementation backed by GORM.
type GormStore struct {
	db *gorm.DB
}

func New(db *gorm.DB) *GormStore { return &GormStore{db: db} }

func (s *GormStore) Create(ctx context.Context, g *model.Goly) error {
	err := s.db.WithContext(ctx).Create(g).Error
	if err == nil {
		return nil
	}
	// Treat any unique-constraint violation as a conflict. Both Postgres
	// (SQLSTATE 23505) and SQLite surface this through GORM as a generic
	// error containing "unique" / "UNIQUE"; matching the message keeps us
	// driver-agnostic for tests.
	if isUniqueViolation(err) {
		return ErrConflict
	}
	return fmt.Errorf("store create: %w", err)
}

func (s *GormStore) Get(ctx context.Context, code string) (*model.Goly, error) {
	var g model.Goly
	err := s.db.WithContext(ctx).Where("goly = ?", code).First(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store get: %w", err)
	}
	return &g, nil
}

// IncrementClicks issues a single atomic UPDATE rather than read-modify-write
// so concurrent redirects don't lose counts. Returns ErrNotFound when no row
// matches the code.
func (s *GormStore) IncrementClicks(ctx context.Context, code string) error {
	res := s.db.WithContext(ctx).Model(&model.Goly{}).
		Where("goly = ?", code).
		UpdateColumn("clicked", gorm.Expr("clicked + 1"))
	if res.Error != nil {
		return fmt.Errorf("store incr: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *GormStore) Delete(ctx context.Context, code string) error {
	res := s.db.WithContext(ctx).Where("goly = ?", code).Delete(&model.Goly{})
	if res.Error != nil {
		return fmt.Errorf("store delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, marker := range []string{"UNIQUE", "unique", "23505", "duplicate key"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}
