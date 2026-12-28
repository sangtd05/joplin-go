package store

import (
	"errors"
	"strings"
	"testing"
)

func TestRewritePostgres(t *testing.T) {
	got := rewriteSQL(Postgres, "SELECT `value` FROM key_values WHERE `key` = ? AND note = 'a?b' AND other = ?")
	want := "SELECT \"value\" FROM key_values WHERE \"key\" = $1 AND note = 'a?b' AND other = $2"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	got = rewriteSQL(Postgres, "INSERT IGNORE INTO item_resources (item_id, resource_id) VALUES (?, ?)")
	want = "INSERT INTO item_resources (item_id, resource_id) VALUES ($1, $2) ON CONFLICT DO NOTHING"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	got = rewriteSQL(Postgres, "SELECT 'it''s ?' FROM t WHERE a = ?")
	want = "SELECT 'it''s ?' FROM t WHERE a = $1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRewriteSQLite(t *testing.T) {
	got := rewriteSQL(SQLite, "INSERT IGNORE INTO item_resources (item_id, resource_id) VALUES (?, ?)")
	want := "INSERT OR IGNORE INTO item_resources (item_id, resource_id) VALUES (?, ?)"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	got = rewriteSQL(SQLite, "SELECT `value` FROM key_values WHERE `key` = ? FOR UPDATE")
	want = "SELECT `value` FROM key_values WHERE `key` = ?"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRewriteMySQLUnchanged(t *testing.T) {
	q := "SELECT `value` FROM key_values WHERE `key` = ? FOR UPDATE"
	if got := rewriteSQL(MySQL, q); got != q {
		t.Fatalf("got %q want %q", got, q)
	}
}

func TestNormalizeSQLiteDSN(t *testing.T) {
	got := normalizeSQLiteDSN("/var/lib/joplin/joplin.db")
	if !strings.HasPrefix(got, "file:/var/lib/joplin/joplin.db?") || !strings.Contains(got, "_pragma=busy_timeout(5000)") || !strings.Contains(got, "_pragma=journal_mode(WAL)") {
		t.Fatalf("dsn = %q", got)
	}
	got = normalizeSQLiteDSN(":memory:")
	if !strings.HasPrefix(got, "file::memory:") || strings.Contains(got, "journal_mode") {
		t.Fatalf("memory dsn = %q", got)
	}
	got = normalizeSQLiteDSN("file:test.db?_pragma=busy_timeout(1000)")
	if strings.Count(got, "_pragma=busy_timeout") != 1 || !strings.Contains(got, "_pragma=journal_mode(WAL)") || !strings.Contains(got, "&") {
		t.Fatalf("custom dsn = %q", got)
	}
}

func TestIsUniqueErr(t *testing.T) {
	for _, msg := range []string{
		"Error 1062: Duplicate entry",
		"ERROR: duplicate key value violates unique constraint \"users_email_unique\" (SQLSTATE 23505)",
		"constraint failed: UNIQUE constraint failed: users.email (2067)",
	} {
		if !IsUniqueErr(errors.New(msg)) {
			t.Fatalf("expected unique error for %q", msg)
		}
	}
	if IsUniqueErr(errors.New("other")) || IsUniqueErr(nil) {
		t.Fatal("unexpected unique error")
	}
}

func TestMigrateStatements(t *testing.T) {
	for _, schema := range []string{schemaMySQL, schemaPostgres, schemaSQLite} {
		stmts := splitStatements(schema)
		if len(stmts) < 10 {
			t.Fatalf("too few statements: %d", len(stmts))
		}
		for _, s := range stmts {
			if strings.HasSuffix(s, ";") || s == "" {
				t.Fatalf("bad statement %q", s)
			}
		}
	}
}
