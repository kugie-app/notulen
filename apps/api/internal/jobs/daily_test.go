package jobs_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type kindArgs struct{ kind string }

func (a kindArgs) Kind() string { return a.kind }

func TestDailySlot(t *testing.T) {
	j := jobs.Daily{Hour: 2}
	for now, want := range map[string]string{
		"2026-12-23T01:59:59+07:00": "2026-12-22T02:00:00+07:00",
		"2026-12-23T02:00:00+07:00": "2026-12-23T02:00:00+07:00",
		// 20:00 UTC is already the next day in WIB.
		"2026-12-31T20:00:00Z": "2027-01-01T02:00:00+07:00",
	} {
		n, _ := time.Parse(time.RFC3339, now)
		w, _ := time.Parse(time.RFC3339, want)
		if got := j.Slot(n); !got.Equal(w) {
			t.Errorf("%s: slot %s, want %s", now, got, want)
		}
	}
}

func TestDailyRunsOnceAndCatchesUp(t *testing.T) {
	c := apitest.New(t)
	ctx := context.Background()
	kind := "test_daily_" + uuid.NewString()
	now := time.Now()
	at := now.Add(-3 * time.Hour).In(time.FixedZone("WIB", 7*3600))
	j := jobs.Daily{Hour: at.Hour(), Minute: at.Minute(), Within: 24 * time.Hour, Args: func() river.JobArgs { return kindArgs{kind} }}
	client, err := jobs.NewInserter(c.Deps.Pool, c.Deps.Log)
	if err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := c.Deps.Pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1`, kind).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	t.Cleanup(func() { _, _ = c.Deps.Pool.Exec(ctx, `DELETE FROM river_job WHERE kind = $1`, kind) })

	// Too late for a job that must not run hours after its time.
	late := j
	late.Within = time.Hour
	if ok, err := client.InsertDue(ctx, c.Deps.Pool, late, now); err != nil || ok {
		t.Fatalf("late job: %v %v", ok, err)
	}
	// Missed while the worker was down: it runs once, however many workers
	// start and however often they restart.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := client.InsertDue(ctx, c.Deps.Pool, j, now); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := count(); n != 1 {
		t.Fatalf("%d jobs, want 1", n)
	}
	// Yesterday's run does not count for today.
	if _, err := c.Deps.Pool.Exec(ctx, `UPDATE river_job SET created_at = created_at - interval '1 day' WHERE kind = $1`, kind); err != nil {
		t.Fatal(err)
	}
	if ok, err := client.InsertDue(ctx, c.Deps.Pool, j, now); err != nil || !ok {
		t.Fatalf("next day: %v %v", ok, err)
	}
	if n := count(); n != 2 {
		t.Fatalf("%d jobs, want 2", n)
	}
}
