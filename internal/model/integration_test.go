package model

import (
	"database/sql"
	"log"
	"os"
	"testing"
	"time"

	"joplin-go/internal/config"
	"joplin-go/internal/store"
)

var testDB *sql.DB
var testCfg *config.Config

func TestMain(m *testing.M) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		dsn = "joplin:joplin@tcp(127.0.0.1:3306)/joplin_test?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true"
	}
	db, err := store.Open(dsn)
	if err != nil {
		log.Fatal(err)
	}
	if err := store.Wait(db, 20*time.Second); err != nil {
		log.Fatal(err)
	}
	if err := store.Migrate(db); err != nil {
		log.Fatal(err)
	}
	cfg := &config.Config{
		Version:           "3.8.1",
		Env:               "dev",
		BaseURL:           "http://localhost:22300",
		EmailLoginEnabled: true,
		LocalAuthEnabled:  true,
		ItemSizeHardLimit: 250000000,
		AuthMode:          "local",
		DSN:               dsn,
	}
	testDB = db
	testCfg = cfg
	code := m.Run()
	os.Exit(code)
}

func resetModelTestDB(t *testing.T) {
	t.Helper()
	for _, table := range []string{"item_resources", "user_items", "changes_2", "share_users", "shares", "items", "sessions", "applications", "users", "key_values"} {
		if _, err := testDB.Exec("DELETE FROM " + table); err != nil {
			t.Fatal(err)
		}
	}
}
