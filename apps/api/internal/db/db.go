// Package db owns the Postgres connection pool, migration loading, and the
// shared types used by the sqlc-generated query layer (in internal/db/sqlc).
//
// We use jackc/pgx/v5 with pgxpool. Migrations are SQL files under ./migrations
// applied with pressly/goose at startup (or out-of-band via cmd/migrate).
package db

import (
	"context"
	"embed"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdecimal "github.com/jackc/pgx-shopspring-decimal"
)

// Migrations is the embedded set of goose SQL migrations. Both the API server
// (for its readiness checks against a known schema version) and the standalone
// cmd/migrate binary read from this same source — there's no second copy that
// could drift.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// Open returns a configured pgxpool.Pool. It pings the database before
// returning so callers fail fast on startup if the URL is wrong or the DB
// is unreachable.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	if dsn == "" {
		return nil, fmt.Errorf("db.Open: DATABASE_URL is empty")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("db.Open: parse DSN: %w", err)
	}

	cfg.MaxConns = 20
	cfg.MinConns = 0
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 1 * time.Minute
	// numeric <-> shopspring/decimal, so money never passes through float64.
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		pgxdecimal.Register(conn.TypeMap())
		return nil
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db.Open: new pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db.Open: ping: %w", err)
	}

	return pool, nil
}
