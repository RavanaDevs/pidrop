// Package db opens the SQLite database, runs migrations, and holds every query.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/RavanaDevs/pidrop/migrations"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// DB holds one connection for writes and a small pool for reads.
// SQLite allows a single writer at a time, so funnelling writes through
// one connection avoids "database is locked" errors under load.
type DB struct {
	w *sql.DB
	r *sql.DB
}

const pragmas = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"

// Open opens (creating if needed) the database at path and migrates it.
// A failed migration returns an error and leaves the database untouched.
func Open(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	w, err := sql.Open("sqlite", path+"?"+pragmas+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	r, err := sql.Open("sqlite", path+"?"+pragmas)
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(4)
	d := &DB{w: w, r: r}

	provider, err := goose.NewProvider(goose.DialectSQLite3, w, migrations.FS)
	if err == nil {
		_, err = provider.Up(ctx)
	}
	if err != nil {
		d.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return d, nil
}

// Close closes both pools.
func (d *DB) Close() error { return errors.Join(d.r.Close(), d.w.Close()) }

// Ping checks that the database answers.
func (d *DB) Ping(ctx context.Context) error {
	var one int
	return d.r.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// Read returns queries that run on the read pool.
func (d *DB) Read() Q { return Q{d.r} }

// Write returns queries that run on the single write connection.
func (d *DB) Write() Q { return Q{d.w} }

// Tx runs fn in a write transaction, committing if fn returns nil.
func (d *DB) Tx(ctx context.Context, fn func(Q) error) error {
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(Q{tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// VacuumInto writes a consistent copy of the database to path.
func (d *DB) VacuumInto(ctx context.Context, path string) error {
	_, err := d.w.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Q runs queries on a pool or inside a transaction.
type Q struct{ q querier }

func affected(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// nullable turns zero values into SQL NULL.
func nullable[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}
