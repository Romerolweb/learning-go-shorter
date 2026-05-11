package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go-shorter/auth"
	"go-shorter/config"
	"go-shorter/httpapi"
	"go-shorter/model"
	"go-shorter/shorten"
	"go-shorter/store"
)

func main() {
	if err := run(context.Background(), os.Stderr); err != nil {
		log.Fatal(err)
	}
}

// run is the testable entry point: it loads config, builds the dependency
// graph, and serves until the context is cancelled (in main: by SIGINT or
// SIGTERM). Splitting this from main keeps os.Exit out of the test path.
func run(ctx context.Context, logOut io.Writer) error {
	logger := log.New(logOut, "", log.LstdFlags)

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	db, err := model.Open(cfg.DSN)
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	srv := httpapi.NewServer(
		store.New(db),
		auth.NewVerifier(cfg.JWTSecret, cfg.JWTIssuer),
		shorten.New(),
		cfg.BaseURL,
	)

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Printf("listening on %s", cfg.Listen)
		err := httpSrv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		logger.Print("shutdown signal received")
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return <-errCh
}
