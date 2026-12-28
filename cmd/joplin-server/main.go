package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"joplin-go/internal/api"
	"joplin-go/internal/config"
	"joplin-go/internal/model"
	"joplin-go/internal/storage"
	"joplin-go/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	storageDriver, err := storage.Load(cfg.StorageDriver)
	if err != nil {
		log.Fatalf("storage: invalid configuration")
	}
	db, err := store.Open(cfg.DBDriver, cfg.DSN)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	if err := store.Wait(db, 60*time.Second); err != nil {
		log.Fatalf("%v", err)
	}
	if err := store.Migrate(db, cfg.DBDriver); err != nil {
		log.Fatalf("migrate database: %v", err)
	}

	svc := model.New(db, cfg)
	svc.Storage = storageDriver
	if err := svc.BootstrapAdmin(); err != nil {
		log.Fatalf("bootstrap admin failed")
	}
	go svc.BackgroundTasks()

	root := api.NewRouter(svc)

	storageName := "database"
	if storageDriver != nil {
		storageName = storageDriver.Name()
	}
	authMode := cfg.AuthMode
	if authMode == "" {
		authMode = "local"
	}
	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("Joplin Server (Go) %s listening on %s (storage=%s auth=%s)", cfg.Version, addr, storageName, authMode)
	if err := http.ListenAndServe(addr, root); err != nil {
		log.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}
