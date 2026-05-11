package main

import (
	"fmt"
	"log"
	"os"

	"go-shorter/model"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run is the testable body of main: load config, run Setup, and fall back to
// appending the error to ./error.log on failure. It returns the original
// error so callers (including tests) can assert on it; failure to write the
// fallback log is intentionally swallowed since it's best-effort.
func run() error {
	dsn, err := model.DSNFromEnv()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if err := model.Setup(dsn); err != nil {
		if f, ferr := os.OpenFile("error.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); ferr == nil {
			_ = model.LogMigrationError(f, err)
			_ = f.Close()
		}
		return fmt.Errorf("setup: %w", err)
	}
	return nil
}
