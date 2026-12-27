package gallery

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite"
)

type row map[string]any

func (r row) str(k string) string {
	if r[k] == nil {
		return ""
	}
	return fmt.Sprint(r[k])
}
func (r row) num(k string) int64 { n, _ := r[k].(int64); return n }

// River and the catalogue share one writer. A separate pool serves reads
// against the same WAL without waiting for a scan batch to commit.
type executor interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
}
type conn struct {
	executor
	tx *sql.Tx
}
type db struct {
	c    conn
	pool *sql.DB
}

func connect(path string) (*db, error) {
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"}
	pool, e := sql.Open("sqlite", uri.String())
	if e != nil {
		return nil, e
	}
	pool.SetMaxOpenConns(1)
	if e = pool.Ping(); e != nil {
		pool.Close()
		return nil, e
	}
	return &db{c: conn{executor: pool}, pool: pool}, nil
}
func (d *db) close()                            { _ = d.pool.Close() }
func (c conn) script(s string) error            { return c.exec(s) }
func (c conn) exec(s string, args ...any) error { _, e := c.Exec(s, args...); return e }
func (c conn) query(s string, args ...any) ([]row, error) {
	rows, e := c.Query(s, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	names, e := rows.Columns()
	if e != nil {
		return nil, e
	}
	values := make([]any, len(names))
	dest := make([]any, len(names))
	for i := range values {
		dest[i] = &values[i]
	}
	out := []row{}
	for rows.Next() {
		if e = rows.Scan(dest...); e != nil {
			return nil, e
		}
		r := make(row, len(names))
		for i, k := range names {
			r[k] = values[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (d *db) query(s string, args ...any) ([]row, error) { return d.c.query(s, args...) }
func (d *db) exec(s string, args ...any) error           { return d.c.exec(s, args...) }
func (d *db) tx(f func(conn) error) error {
	tx, e := d.pool.BeginTx(context.Background(), nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = f(conn{executor: tx, tx: tx}); e != nil {
		return e
	}
	return tx.Commit()
}
