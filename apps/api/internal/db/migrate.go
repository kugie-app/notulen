package db

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // register pgx as a database/sql driver for goose
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// MigrationDirection is the direction the cmd/migrate binary should move in.
type MigrationDirection string

const (
	MigrateUp     MigrationDirection = "up"
	MigrateDown   MigrationDirection = "down"
	MigrateStatus MigrationDirection = "status"
	MigrateReset  MigrationDirection = "reset"
)

// Migrate applies (or rolls back) the embedded migrations against the given
// pool. It opens a sql.DB on top of the pool's config so it can hand goose
// the *sql.DB it expects.
func Migrate(ctx context.Context, pool *pgxpool.Pool, dir MigrationDirection) error {
	dsn := pool.Config().ConnConfig.ConnString()
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("migrate: open sql.DB: %w", err)
	}
	defer sqlDB.Close()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("migrate: locker: %w", err)
	}
	files, err := fs.Sub(Migrations, "migrations")
	if err != nil {
		return err
	}
	// A dedicated provider avoids package-global configuration and holds a
	// PostgreSQL session lock through schema discovery and migration execution.
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, files, goose.WithSessionLocker(locker),
		// Modules own number ranges and land in any order, so a lower-numbered
		// migration may arrive after a higher one has run.
		goose.WithAllowOutofOrder(true))
	if err != nil {
		return fmt.Errorf("migrate: provider: %w", err)
	}
	switch dir {
	case MigrateUp:
		_, err = provider.Up(ctx)
	case MigrateDown:
		_, err = provider.Down(ctx)
	case MigrateStatus:
		var statuses []*goose.MigrationStatus
		statuses, err = provider.Status(ctx)
		if err == nil {
			for _, status := range statuses {
				fmt.Printf("%05d %s\n", status.Source.Version, status.State)
			}
		}
	case MigrateReset:
		_, err = provider.DownTo(ctx, 0)
	default:
		return fmt.Errorf("migrate: unknown direction %q", dir)
	}
	return err
}
