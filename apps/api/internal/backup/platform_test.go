package backup_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/backup"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestRetainDailyAndWeekly(t *testing.T) {
	// One backup a night at 02:00 WIB (19:00 UTC the day before) for 120
	// nights ending 2026-12-18, plus a second (manual) one on the last day.
	end := at("2026-12-17T19:00:00Z")
	var all []backup.Backup
	for i := 0; i < 120; i++ {
		all = append(all, backup.Backup{ID: uuid.New(), Key: "k", TakenAt: end.AddDate(0, 0, -i)})
	}
	manual := backup.Backup{ID: uuid.New(), TakenAt: at("2026-12-18T05:00:00Z")}
	all = append(all, manual)
	keep, drop := backup.Retain(all, 14, 8)
	if len(keep)+len(drop) != len(all) {
		t.Fatal("lost backups")
	}
	if keep[0].ID != manual.ID {
		t.Fatal("newest backup not kept first")
	}
	// The 02:00 backup on the last day loses to the later manual one.
	days := map[string]int{}
	weeks := map[string]bool{}
	oldest := keep[0].TakenAt
	for _, b := range keep {
		days[b.TakenAt.In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02")]++
		y, w := b.TakenAt.In(time.FixedZone("WIB", 7*3600)).ISOWeek()
		weeks[time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")+"-"+string(rune('A'+w))] = true
		if b.TakenAt.Before(oldest) {
			oldest = b.TakenAt
		}
	}
	for d, n := range days {
		if n > 1 {
			t.Fatalf("day %s kept %d times", d, n)
		}
	}
	// 14 daily (18 Dec back to 5 Dec) plus the newest of each of 8 ISO weeks
	// (W51..W44); W51, W50 and W49 are already among the dailies, so five
	// Sundays are added: 29, 22, 15, 8 and 1 Nov.
	if len(weeks) != 8 {
		t.Fatalf("kept %d weeks", len(weeks))
	}
	if len(keep) != 14+5 {
		t.Fatalf("kept %d, want 19", len(keep))
	}
	// The oldest kept is the Sunday ending ISO week 44 (1 Nov 2026).
	if got := oldest.In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02"); got != "2026-11-01" {
		t.Fatalf("oldest kept %s", got)
	}
	// Fewer backups than slots: keep everything.
	keep, drop = backup.Retain(all[:5], 14, 8)
	if len(keep) != 5 || len(drop) != 0 {
		t.Fatalf("small set: %d/%d", len(keep), len(drop))
	}
	// Order of the input doesn't matter.
	rev := append([]backup.Backup(nil), all...)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	k2, _ := backup.Retain(rev, 14, 8)
	if len(k2) != 19 || k2[0].ID != manual.ID {
		t.Fatal("result depends on input order")
	}
}

func TestPlatformBackupWithPgDump(t *testing.T) {
	out, err := exec.Command("pg_dump", "--version").Output()
	if err != nil {
		t.Skip("pg_dump not installed")
	}
	if !strings.Contains(string(out), " 16") && !strings.Contains(string(out), " 17") && !strings.Contains(string(out), " 18") {
		t.Skipf("pg_dump too old for the server: %s", out)
	}
	c := apitest.New(t)
	c.Deps.Cfg.BackupPrefix = "test-backups/" + uuid.NewString()
	store := newMem()
	ctx := context.Background()
	if err := backup.RunPlatformBackup(ctx, c.Deps, store, time.Now()); err != nil {
		t.Fatal(err)
	}
	var key string
	var size int64
	if err := c.Deps.Pool.QueryRow(ctx, `SELECT object_key, size_bytes FROM platform_backups WHERE object_key LIKE $1`, c.Deps.Cfg.BackupPrefix+"/%").Scan(&key, &size); err != nil {
		t.Fatal(err)
	}
	b, err := store.Get(ctx, key)
	if err != nil || int64(len(b)) != size || !strings.HasPrefix(string(b), "PGDMP") {
		t.Fatalf("dump %s: %d bytes, %v", key, len(b), err)
	}
}

func TestBackupStatus(t *testing.T) {
	c := apitest.New(t)
	ctx := context.Background()
	// Far in the future, so other tests' backups are all old.
	now := time.Now().AddDate(50, 0, 0)
	key := "status-test/" + uuid.NewString()
	t.Cleanup(func() { _, _ = c.Deps.Pool.Exec(ctx, `DELETE FROM platform_backups WHERE object_key = $1`, key) })
	if _, err := c.Deps.Pool.Exec(ctx, `INSERT INTO platform_backups (object_key, size_bytes, taken_at) VALUES ($1, 1, $2)`, key, now); err != nil {
		t.Fatal(err)
	}
	for age, want := range map[time.Duration]string{25 * time.Hour: "ok", 27 * time.Hour: "stale"} {
		if got, err := backup.Status(ctx, c.Deps.Pool, now.Add(age)); err != nil || got != want {
			t.Errorf("after %s: %s, want %s (%v)", age, got, want, err)
		}
	}
}
