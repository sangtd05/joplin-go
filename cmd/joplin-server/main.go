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
	"joplin-go/internal/store"
)

func main() {
	cfg := config.Load()
	db, err := store.Open(cfg.DSN)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	if err := store.Wait(db, 60*time.Second); err != nil {
		log.Fatalf("%v", err)
	}
	if err := store.Migrate(db); err != nil {
		log.Fatalf("migrate database: %v", err)
	}

	svc := model.New(db, cfg)
	if err := svc.BootstrapAdmin(); err != nil {
		log.Fatalf("bootstrap admin: %v", err)
	}
	go svc.BackgroundTasks()

	root := api.NewRouter(svc)

	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("Joplin Server (Go) %s listening on %s", cfg.Version, addr)
	if err := http.ListenAndServe(addr, root); err != nil {
		log.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}
