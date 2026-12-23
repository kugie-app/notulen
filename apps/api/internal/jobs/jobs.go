// Package jobs runs background work on River, a job queue stored in the same
// Postgres as the books, so self-hosters need no Redis. Jobs can be enqueued
// inside the same transaction as the change that caused them.
//
// Modules register workers with Register in their init-time wiring (see
// cmd/worker), and enqueue with Insert / InsertTx.
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Client wraps a River client. An insert-only client (no workers) is used by
// the API; the worker process runs the full client.
type Client struct {
	*river.Client[pgx.Tx]
}

// Workers is the registry the worker process fills.
var registry = river.NewWorkers()

// Register adds a worker. Call before NewWorker.
func Register[T river.JobArgs](w river.Worker[T]) { river.AddWorker(registry, w) }

// Periodic jobs registered by modules.
var periodic []*river.PeriodicJob

// RegisterPeriodic runs args when the worker starts and then on interval. The
// job must be safe to run again at any time. Use RegisterDaily for a job that
// belongs to a time of day.
func RegisterPeriodic(interval time.Duration, args func() river.JobArgs) {
	periodic = append(periodic, river.NewPeriodicJob(river.PeriodicInterval(interval),
		func() (river.JobArgs, *river.InsertOpts) { return args(), nil },
		&river.PeriodicJobOpts{RunOnStart: true}))
}

// Migrate applies River's own schema.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	_, err = m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	return err
}

// NewInserter returns a client that can only enqueue jobs.
func NewInserter(pool *pgxpool.Pool, log *slog.Logger) (*Client, error) {
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: log})
	if err != nil {
		return nil, fmt.Errorf("jobs: inserter: %w", err)
	}
	return &Client{c}, nil
}

// NewWorker returns a client that runs registered workers.
func NewWorker(pool *pgxpool.Pool, log *slog.Logger) (*Client, error) {
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger:       log,
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}, "email": {MaxWorkers: 5}, "heavy": {MaxWorkers: 2}},
		Workers:      registry,
		PeriodicJobs: periodic,
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: worker: %w", err)
	}
	return &Client{c}, nil
}
