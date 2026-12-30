//go:build harmony || mobile

// The MyGo database plugin needs a MyGo app. The native phone and HarmonyOS
// clients have none: link SQLite with FTS5 into the library, using the same parameter and row conventions.
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type OpenOptions struct{ BusyTimeout time.Duration }
type Result struct{ Changes, LastInsertID int64 }
type Rows struct {
	Columns []string
	Values  [][]any
}
type DB struct{ db *sql.DB }
type Tx struct{ tx *sql.Tx }

func Open(ctx context.Context, path string, opts OpenOptions) (*DB, error) {
	path = filepath.ToSlash(path)
	if len(path) > 2 && path[1] == ':' {
		path = "/" + path
	} else if strings.HasPrefix(path, "//") {
		path = "//" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: fmt.Sprintf("_busy_timeout=%d&_foreign_keys=on&_txlock=immediate", opts.BusyTimeout.Milliseconds())}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db}, nil
}
func (d *DB) Close() error { return d.db.Close() }
func read(rows *sql.Rows, err error) (Rows, error) {
	var out Rows
	if err != nil {
		return out, err
	}
	defer rows.Close()
	if out.Columns, err = rows.Columns(); err != nil {
		return out, err
	}
	refs := make([]any, len(out.Columns))
	for rows.Next() {
		values := make([]any, len(refs))
		for i := range refs {
			refs[i] = &values[i]
		}
		if err = rows.Scan(refs...); err != nil {
			return Rows{}, err
		}
		out.Values = append(out.Values, values)
	}
	return out, rows.Err()
}
func result(r sql.Result, e error) (Result, error) {
	if e != nil {
		return Result{}, e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return Result{}, e
	}
	id, e := r.LastInsertId()
	return Result{n, id}, e
}
func (d *DB) Query(ctx context.Context, q string, a ...any) (Rows, error) {
	return read(d.db.QueryContext(ctx, q, a...))
}
func (d *DB) Execute(ctx context.Context, q string, a ...any) (Result, error) {
	return result(d.db.ExecContext(ctx, q, a...))
}
func (t *Tx) Query(q string, a ...any) (Rows, error)     { return read(t.tx.Query(q, a...)) }
func (t *Tx) Execute(q string, a ...any) (Result, error) { return result(t.tx.Exec(q, a...)) }
func (d *DB) TransactionFunc(ctx context.Context, fn func(*Tx) error) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(&Tx{tx}); err != nil {
		return err
	}
	return tx.Commit()
}
