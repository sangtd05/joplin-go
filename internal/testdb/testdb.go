package testdb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"joplin-go/internal/config"
	"joplin-go/internal/store"
)

const defaultMySQLDSN = "joplin:joplin@tcp(127.0.0.1:3306)/joplin_test?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true"

type Handle struct {
	DB     *sql.DB
	Driver string
	DSN    string
	dir    string
	lock   *sql.Conn
}

func (h *Handle) Close() {
	if h.lock != nil {
		switch h.Driver {
		case "mysql":
			_, _ = h.lock.ExecContext(context.Background(), "SELECT RELEASE_LOCK('joplin_test_suite')")
		case "postgres":
			_, _ = h.lock.ExecContext(context.Background(), "SELECT pg_advisory_unlock(727274)")
		}
		_ = h.lock.Close()
	}
	if h.DB != nil {
		_ = h.DB.Close()
	}
	if h.dir != "" {
		_ = os.RemoveAll(h.dir)
	}
}

func Open() (*Handle, error) {
	driver := "mysql"
	dsn := ""
	if raw := os.Getenv("TEST_DB"); raw != "" {
		d, parsed, err := config.DSNFromURL(raw)
		if err != nil {
			return nil, err
		}
		driver, dsn = d, parsed
	} else if legacy := os.Getenv("TEST_DSN"); legacy != "" {
		dsn = legacy
	} else {
		dsn = defaultMySQLDSN
	}

	h := &Handle{Driver: driver}
	if driver == "sqlite" {
		dir, err := os.MkdirTemp("", "joplin-testdb-*")
		if err != nil {
			return nil, err
		}
		h.dir = dir
		dsn = filepath.Join(dir, "joplin_test.db")
	}
	h.DSN = dsn

	db, err := store.Open(driver, dsn)
	if err != nil {
		h.Close()
		return nil, err
	}
	h.DB = db
	if err := store.Wait(db, 20*time.Second); err != nil {
		h.Close()
		return nil, err
	}
	if err := acquireLock(h); err != nil {
		h.Close()
		return nil, err
	}
	if err := store.Migrate(db, driver); err != nil {
		h.Close()
		return nil, err
	}
	return h, nil
}

func acquireLock(h *Handle) error {
	switch h.Driver {
	case "mysql":
		conn, err := h.DB.Conn(context.Background())
		if err != nil {
			return err
		}
		var got sql.NullInt64
		if err := conn.QueryRowContext(context.Background(), "SELECT GET_LOCK('joplin_test_suite', 120)").Scan(&got); err != nil || got.Int64 != 1 {
			_ = conn.Close()
			return fmt.Errorf("could not acquire test database lock: %v", err)
		}
		h.lock = conn
	case "postgres":
		conn, err := h.DB.Conn(context.Background())
		if err != nil {
			return err
		}
		if _, err := conn.ExecContext(context.Background(), "SELECT pg_advisory_lock(727274)"); err != nil {
			_ = conn.Close()
			return fmt.Errorf("could not acquire test database lock: %w", err)
		}
		h.lock = conn
	}
	return nil
}
