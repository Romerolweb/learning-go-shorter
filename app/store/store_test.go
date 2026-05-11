package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"go-shorter/model"
)

func newTestStore(t *testing.T) *GormStore {
	t.Helper()
	conn, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := model.Migrate(conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(conn)
}

// newConcurrentTestStore returns a store backed by a file-based SQLite DB
// in WAL mode with a generous busy-timeout. File-based + WAL (rather than
// shared in-memory cache) is the configuration SQLite is happy to take
// concurrent writes against without spurious SQLITE_LOCKED errors.
func newConcurrentTestStore(t *testing.T) *GormStore {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	conn, err := gorm.Open(
		sqlite.Open(path+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL"),
		&gorm.Config{},
	)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := model.Migrate(conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(conn)
}

func TestCreateAndGet(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	g := &model.Goly{Redirect: "https://example.com", Goly: "abc"}
	if err := s.Create(ctx, g); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if g.ID == 0 {
		t.Error("expected Create to assign an ID")
	}

	got, err := s.Get(ctx, "abc")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Redirect != "https://example.com" {
		t.Errorf("Redirect = %q", got.Redirect)
	}
}

func TestGetNotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.Get(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestCreateDuplicateReturnsConflict(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, &model.Goly{Redirect: "https://a", Goly: "dup"}); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	err := s.Create(ctx, &model.Goly{Redirect: "https://b", Goly: "dup"})
	if !errors.Is(err, ErrConflict) {
		t.Errorf("want ErrConflict, got %v", err)
	}
}

func TestIncrementClicksAccumulates(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, &model.Goly{Redirect: "https://x", Goly: "hit"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	for i := 0; i < 5; i++ {
		if err := s.IncrementClicks(ctx, "hit"); err != nil {
			t.Fatalf("IncrementClicks: %v", err)
		}
	}

	got, err := s.Get(ctx, "hit")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Clicked != 5 {
		t.Errorf("Clicked = %d, want 5", got.Clicked)
	}
}

// TestIncrementClicksConcurrent fires N goroutines at the same code and
// asserts no updates are lost. This exercises the atomic UPDATE path: a
// naive read-modify-write would drop increments here.
func TestIncrementClicksConcurrent(t *testing.T) {
	s := newConcurrentTestStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, &model.Goly{Redirect: "https://x", Goly: "race"}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	const N = 50
	var wg sync.WaitGroup
	wg.Add(N)
	errs := make(chan error, N)
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			<-start
			if err := s.IncrementClicks(ctx, "race"); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("IncrementClicks: %v", err)
	}

	got, err := s.Get(ctx, "race")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Clicked != N {
		t.Errorf("Clicked = %d, want %d (lost updates)", got.Clicked, N)
	}
}

func TestIncrementClicksNotFound(t *testing.T) {
	s := newTestStore(t)
	err := s.IncrementClicks(context.Background(), "nope")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestDelete(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, &model.Goly{Redirect: "https://x", Goly: "del"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := s.Delete(ctx, "del"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(ctx, "del"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after Delete, Get returned %v, want ErrNotFound", err)
	}
}

func TestDeleteNotFound(t *testing.T) {
	s := newTestStore(t)
	if err := s.Delete(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
