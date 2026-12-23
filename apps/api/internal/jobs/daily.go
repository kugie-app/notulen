package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

var wib = time.FixedZone("WIB", 7*3600)

// Daily is a job that runs once a day at Hour:Minute WIB. If the worker was
// down at that time the job runs as soon as it is back, unless Within has
// passed; then it waits for the next day.
//
// Whether a run is due is read from the job table and not from a timer: a
// River periodic job starts counting again whenever the worker restarts, so
// with a release a day a 24 hour interval never ends. Within is at most 24
// hours, because River deletes finished jobs after that.
type Daily struct {
	Hour, Minute int
	Within       time.Duration
	Args         func() river.JobArgs
}

// Slot is the latest time at or before now that the job should have run.
func (j Daily) Slot(now time.Time) time.Time {
	t := now.In(wib)
	s := time.Date(t.Year(), t.Month(), t.Day(), j.Hour, j.Minute, 0, 0, wib)
	if s.After(now) {
		s = s.AddDate(0, 0, -1)
	}
	return s
}

var daily []Daily

// RegisterDaily adds a daily job. Call it from app.OnWorker.
func RegisterDaily(j Daily) { daily = append(daily, j) }

// RunDaily enqueues the registered daily jobs when they are due, until ctx ends.
func (c *Client) RunDaily(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		for _, j := range daily {
			if ok, err := c.InsertDue(ctx, pool, j, time.Now()); err != nil && ctx.Err() == nil {
				log.Error("daily job not enqueued", "kind", j.Args().Kind(), "err", err)
			} else if ok {
				log.Info("daily job enqueued", "kind", j.Args().Kind())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// InsertDue enqueues j if it is due and has not been enqueued since its slot.
// The lock keeps two workers from both adding it.
func (c *Client) InsertDue(ctx context.Context, pool *pgxpool.Pool, j Daily, now time.Time) (bool, error) {
	slot := j.Slot(now)
	if now.Sub(slot) > j.Within {
		return false, nil
	}
	args, inserted := j.Args(), false
	err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('daily:' || $1))`, args.Kind()); err != nil {
			return err
		}
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM river_job WHERE kind = $1 AND created_at >= $2)`, args.Kind(), slot).Scan(&done); err != nil || done {
			return err
		}
		_, err := c.InsertTx(ctx, tx, args, nil)
		inserted = err == nil
		return err
	})
	return inserted && err == nil, err
}
