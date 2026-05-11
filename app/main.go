package main

import (
	"log"
	"os"

	"go-shorter/model"
)

func main() {
	dsn, err := model.DSNFromEnv()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if err := model.Setup(dsn); err != nil {
		f, ferr := os.OpenFile("error.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if ferr != nil {
			log.Fatalf("setup failed and could not open error.log: setup=%v open=%v", err, ferr)
		}
		defer f.Close()
		if logErr := model.LogMigrationError(f, err); logErr != nil {
			log.Fatalf("setup failed and could not write error.log: setup=%v write=%v", err, logErr)
		}
		log.Fatalf("setup: %v", err)
	}
}
