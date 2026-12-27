package config

import (
	"strings"
	"testing"
)

func TestDSNFromMySQLURL(t *testing.T) {
	dsn, err := DSNFromMySQLURL("mysql://joplin:s3cr3t@ocrss-mysql-dev:3306/joplin")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dsn, "joplin:s3cr3t@tcp(ocrss-mysql-dev:3306)/joplin?") {
		t.Fatalf("dsn = %q", dsn)
	}
	if !strings.Contains(dsn, "charset=utf8mb4") || !strings.Contains(dsn, "multiStatements=true") {
		t.Fatalf("dsn params = %q", dsn)
	}

	dsn, err = DSNFromMySQLURL("mysql://u:p%40ss@db.example.com/joplin_test?parseTime=true")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "u:p@ss@tcp(db.example.com:3306)/joplin_test?") {
		t.Fatalf("password decoding dsn = %q", dsn)
	}
	if !strings.Contains(dsn, "parseTime=true") {
		t.Fatalf("extra param missing = %q", dsn)
	}

	for _, bad := range []string{
		"postgres://u:p@h/db",
		"mysql://h/db",
		"mysql://u:p@h/",
		"mysql://:p@h/db",
		"not a url",
	} {
		if _, err := DSNFromMySQLURL(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	t.Setenv("JOPLIN_AUTH_MODE", "bogus")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid auth mode")
	}
	t.Setenv("JOPLIN_AUTH_MODE", "opencloud")
	t.Setenv("OPENCLOUD_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for opencloud mode without URL")
	}
	t.Setenv("OPENCLOUD_URL", "http://opencloud:9200")
	t.Setenv("JOPLIN_DB", "mysql://joplin:pass@127.0.0.1:3306/joplin")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthMode != "opencloud" || cfg.OpenCloudURL != "http://opencloud:9200" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if !strings.HasPrefix(cfg.DSN, "joplin:pass@tcp(127.0.0.1:3306)/joplin?") {
		t.Fatalf("dsn = %q", cfg.DSN)
	}
	t.Setenv("JOPLIN_ADMIN_EMAILS", " Boss@Example.com , alice@example.com ")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AdminEmails) != 2 || cfg.AdminEmails[0] != "boss@example.com" {
		t.Fatalf("admin emails = %v", cfg.AdminEmails)
	}
}
