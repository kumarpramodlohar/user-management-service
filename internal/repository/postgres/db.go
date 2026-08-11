// Package postgres is the PostgreSQL secondary adapter: it implements
// domain.UserRepository (in user_repository.go) against a real database.
// Nothing outside this package should import database/sql, sqlx, or pgx —
// service and handler code depends only on the domain.UserRepository
// interface, never on this package's concrete types.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	// Registers the "pgx" database/sql driver as a side effect of import.
	// We use pgx's stdlib compatibility layer (not pgx's native pool)
	// specifically so sqlx — which is built on database/sql — can drive it.
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Options configures the connection pool.
//
// This is a plain struct of scalar values rather than config.DBConfig on
// purpose: this package should be constructible and testable without
// depending on internal/config, which is an application-wiring concern, not
// a persistence concern. internal/app (F9) is the only place that reads
// config.DBConfig and translates it into an Options value — this package
// never imports internal/config.
type Options struct {
	// DSN is a full PostgreSQL connection string, e.g.
	// "postgres://user:pass@host:5432/dbname?sslmode=disable".
	DSN string

	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration

	// PingTimeout bounds the initial connectivity check in New. Defaults to
	// 5s when zero.
	PingTimeout time.Duration
}

// DB wraps *sqlx.DB. The wrapper exists so this package can attach
// PostgreSQL-specific behavior (HealthCheck) without polluting *sqlx.DB's
// own method set, and so callers depend on postgres.DB rather than sqlx
// directly.
type DB struct {
	*sqlx.DB
}

// New opens a connection pool and verifies connectivity before returning.
// Failing fast here means a misconfigured DSN or an unreachable database
// surfaces at startup, not on the first request that happens to touch it.
func New(ctx context.Context, opts Options) (*DB, error) {
	sqlDB, err := sqlx.Open("pgx", opts.DSN)
	if err != nil {
		return nil, fmt.Errorf("postgres: open: %w", err)
	}

	sqlDB.SetMaxOpenConns(opts.MaxOpenConns)
	sqlDB.SetMaxIdleConns(opts.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(opts.ConnMaxLifetime)

	pingTimeout := opts.PingTimeout
	if pingTimeout <= 0 {
		pingTimeout = 5 * time.Second
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}

	return &DB{DB: sqlDB}, nil
}

// HealthCheck reports whether the database is reachable. Intended for the
// GET /healthz endpoint (F8), which needs a bounded check that cannot hang
// a health probe indefinitely if the network is degraded rather than fully
// down.
func (db *DB) HealthCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return db.PingContext(ctx)
}

// Close releases the underlying connection pool. Safe to call once during
// graceful shutdown (F9).
func (db *DB) Close() error {
	return db.DB.Close()
}
