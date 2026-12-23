package backup

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
)

// Retention: how many daily and weekly platform backups to keep.
const (
	KeepDaily  = 14
	KeepWeekly = 8
)

// Backup is a stored platform backup.
type Backup struct {
	ID      uuid.UUID
	Key     string
	TakenAt time.Time
}

var wib = time.FixedZone("WIB", 7*3600)

// Retain splits backups into those to keep and those to delete: the newest
// backup of each of the daily most recent days that have one, plus the
// newest backup of each of the weekly most recent ISO weeks that have one
// (days and weeks in WIB). Order of the input doesn't matter; both outputs
// are newest first.
func Retain(backups []Backup, daily, weekly int) (keep, drop []Backup) {
	sorted := append([]Backup(nil), backups...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].TakenAt.After(sorted[j].TakenAt) })
	kept := map[int]bool{}
	days, weeks := map[string]bool{}, map[string]bool{}
	for i, b := range sorted {
		t := b.TakenAt.In(wib)
		day := t.Format("2006-01-02")
		y, w := t.ISOWeek()
		week := fmt.Sprintf("%d-W%02d", y, w)
		if !days[day] && len(days) < daily {
			days[day] = true
			kept[i] = true
		}
		if !weeks[week] && len(weeks) < weekly {
			weeks[week] = true
			kept[i] = true
		}
	}
	for i, b := range sorted {
		if kept[i] {
			keep = append(keep, b)
		} else {
			drop = append(drop, b)
		}
	}
	return keep, drop
}

// StaleAfter is how old the newest backup may be before /readyz reports it.
const StaleAfter = 26 * time.Hour

// Status is "ok", "stale" when the newest stored backup is older than
// StaleAfter, or "none".
func Status(ctx context.Context, pool *pgxpool.Pool, now time.Time) (string, error) {
	var last *time.Time
	if err := pool.QueryRow(ctx, `SELECT max(taken_at) FROM platform_backups WHERE deleted_at IS NULL`).Scan(&last); err != nil {
		return "", err
	}
	switch {
	case last == nil:
		return "none", nil
	case now.Sub(*last) > StaleAfter:
		return "stale", nil
	}
	return "ok", nil
}

// PlatformBackupArgs runs the nightly pg_dump.
type PlatformBackupArgs struct{}

func (PlatformBackupArgs) Kind() string { return "platform_backup" }
func (PlatformBackupArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "heavy", MaxAttempts: 8}
}

// PlatformBackupWorker runs PlatformBackupArgs.
type PlatformBackupWorker struct {
	river.WorkerDefaults[PlatformBackupArgs]
	D *app.Deps
}

func (w *PlatformBackupWorker) Timeout(*river.Job[PlatformBackupArgs]) time.Duration {
	return 2 * time.Hour
}

func (w *PlatformBackupWorker) Work(ctx context.Context, _ *river.Job[PlatformBackupArgs]) error {
	if !w.D.Cfg.BackupEnabled {
		return nil
	}
	return RunPlatformBackup(ctx, w.D, files(w.D), time.Now())
}

// RunPlatformBackup dumps the whole database with pg_dump (custom format),
// stores it under BACKUP_PREFIX/YYYY/MM/DD/ and applies the retention.
func RunPlatformBackup(ctx context.Context, d *app.Deps, store Blobs, now time.Time) error {
	if store == nil {
		return fmt.Errorf("backup: object storage is not configured")
	}
	f, err := os.CreateTemp("", "notulen-*.dump")
	if err != nil {
		return err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	bin := d.Cfg.PgDumpPath
	if bin == "" {
		bin = "pg_dump"
	}
	cmd := exec.CommandContext(ctx, bin, "--format=custom", "--no-owner", "--no-privileges", "--file="+path, "--dbname="+d.Cfg.DatabaseURL)
	if out, err := cmd.CombinedOutput(); err != nil {
		// pg_dump never prints the password, but trim output anyway.
		return fmt.Errorf("backup: pg_dump: %w: %s", err, strings.TrimSpace(string(out)))
	}
	f, err = os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	t := now.UTC()
	prefix := strings.Trim(d.Cfg.BackupPrefix, "/")
	if prefix == "" {
		prefix = "platform-backups"
	}
	key := fmt.Sprintf("%s/%s/notulen-%s.dump", prefix, t.Format("2006/01/02"), t.Format("20060102T150405Z"))
	if _, err := store.Put(ctx, key, f, st.Size(), "application/octet-stream"); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO platform_backups (object_key, size_bytes, taken_at) VALUES ($1, $2, $3)`, key, st.Size(), now); err != nil {
		return err
	}
	d.Log.Info("platform backup stored", "key", key, "bytes", st.Size())
	return ApplyRetention(ctx, d, store)
}

// ApplyRetention deletes the platform backups Retain drops.
func ApplyRetention(ctx context.Context, d *app.Deps, store Blobs) error {
	rows, err := d.Pool.Query(ctx, `SELECT id, object_key, taken_at FROM platform_backups WHERE deleted_at IS NULL`)
	if err != nil {
		return err
	}
	var all []Backup
	for rows.Next() {
		var b Backup
		if err := rows.Scan(&b.ID, &b.Key, &b.TakenAt); err != nil {
			rows.Close()
			return err
		}
		all = append(all, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	_, drop := Retain(all, KeepDaily, KeepWeekly)
	for _, b := range drop {
		if err := store.Delete(ctx, b.Key); err != nil {
			return err
		}
		if _, err := d.Pool.Exec(ctx, `UPDATE platform_backups SET deleted_at = now() WHERE id = $1`, b.ID); err != nil {
			return err
		}
	}
	return nil
}
