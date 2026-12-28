package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/stdlib"
	"modernc.org/sqlite"
)

func init() {
	sql.Register("joplin-"+string(MySQL), &rewriteDriver{base: &mysql.MySQLDriver{}, dialect: MySQL})
	sql.Register("joplin-"+string(Postgres), &rewriteDriver{base: stdlib.GetDefaultDriver(), dialect: Postgres})
	sql.Register("joplin-"+string(SQLite), &rewriteDriver{base: &sqlite.Driver{}, dialect: SQLite})
}

type rewriteDriver struct {
	base    driver.Driver
	dialect Dialect
}

func (d *rewriteDriver) Open(name string) (driver.Conn, error) {
	conn, err := d.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &rewriteConn{Conn: conn, dialect: d.dialect}, nil
}

type rewriteConn struct {
	driver.Conn
	dialect Dialect
}

func (c *rewriteConn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(rewriteSQL(c.dialect, query))
}

func (c *rewriteConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	query = rewriteSQL(c.dialect, query)
	if pc, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return pc.PrepareContext(ctx, query)
	}
	return c.Conn.Prepare(query)
}

func (c *rewriteConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	ec, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return ec.ExecContext(ctx, rewriteSQL(c.dialect, query), args)
}

func (c *rewriteConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	qc, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return qc.QueryContext(ctx, rewriteSQL(c.dialect, query), args)
}

func (c *rewriteConn) Begin() (driver.Tx, error) {
	return c.Conn.Begin()
}

func (c *rewriteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := c.Conn.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	if opts.Isolation != 0 || opts.ReadOnly {
		return nil, errors.New("transaction options are not supported by this driver")
	}
	return c.Conn.Begin()
}

func (c *rewriteConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *rewriteConn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *rewriteConn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

func rewriteSQL(d Dialect, query string) string {
	switch d {
	case Postgres:
		return rewritePostgres(query)
	case SQLite:
		return rewriteSQLite(query)
	default:
		return query
	}
}

func rewriteSQLite(query string) string {
	q := strings.Replace(query, "INSERT IGNORE INTO", "INSERT OR IGNORE INTO", 1)
	q = strings.Replace(q, " FOR UPDATE", "", 1)
	return q
}

func rewritePostgres(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)
	inString := false
	argN := 0
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if inString {
			b.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(query) && query[i+1] == '\'' {
					b.WriteByte('\'')
					i++
				} else {
					inString = false
				}
			}
			continue
		}
		switch ch {
		case '\'':
			inString = true
			b.WriteByte(ch)
		case '`':
			b.WriteByte('"')
		case '?':
			argN++
			fmt.Fprintf(&b, "$%d", argN)
		default:
			b.WriteByte(ch)
		}
	}
	out := b.String()
	if strings.HasPrefix(out, "INSERT IGNORE INTO") {
		out = "INSERT INTO" + strings.TrimPrefix(out, "INSERT IGNORE INTO") + " ON CONFLICT DO NOTHING"
	}
	return out
}
