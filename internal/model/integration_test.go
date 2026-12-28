package model

import (
	"database/sql"
	"log"
	"os"
	"testing"

	"joplin-go/internal/config"
	"joplin-go/internal/testdb"
)

var testDB *sql.DB
var testCfg *config.Config

func TestMain(m *testing.M) {
	h, err := testdb.Open()
	if err != nil {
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
		DBDriver:          h.Driver,
		DSN:               h.DSN,
	}
	testDB = h.DB
	testCfg = cfg
	code := m.Run()
	h.Close()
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
