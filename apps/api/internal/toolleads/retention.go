package toolleads

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/storage"
)

const (
	// FilesPrefix is where emailed documents wait. The clean-up deletes under
	// this prefix and nowhere else: the bucket also holds customers' files.
	FilesPrefix = "tool-files/"
	// KeepFiles is how long an emailed document stays in storage.
	KeepFiles = 7 * 24 * time.Hour
	// KeepLeadMonths is how long a lead is kept after its last contact.
	KeepLeadMonths = 12

	retentionWindow = 20 * time.Hour
)

// RetentionArgs is the daily clean-up of documents and leads.
type RetentionArgs struct{}

// Kind names the job.
func (RetentionArgs) Kind() string { return "tool_leads_retention" }

// RetentionWorker runs RetentionArgs.
type RetentionWorker struct {
	river.WorkerDefaults[RetentionArgs]
	d *app.Deps
}

// Timeout allows for a long listing.
func (*RetentionWorker) Timeout(*river.Job[RetentionArgs]) time.Duration { return 15 * time.Minute }

// Work deletes what is past its time. One half failing doesn't stop the other.
func (w *RetentionWorker) Work(ctx context.Context, _ *river.Job[RetentionArgs]) error {
	var ferr error
	files := 0
	if w.d.Files != nil {
		files, ferr = PurgeFiles(ctx, w.d.Files, time.Now())
	}
	leads, lerr := PurgeLeads(ctx, w.d.Pool, time.Now())
	w.d.Log.Info("tool leads clean-up", "files", files, "leads", leads)
	return errors.Join(ferr, lerr)
}

// FileStore is the part of object storage the clean-up needs.
type FileStore interface {
	List(ctx context.Context, prefix string) ([]storage.Object, error)
	Delete(ctx context.Context, key string) error
}

// PurgeFiles deletes emailed documents older than KeepFiles.
func PurgeFiles(ctx context.Context, files FileStore, now time.Time) (int, error) {
	objects, err := files.List(ctx, FilesPrefix)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range objects {
		// Don't rely on the store having honoured the prefix or sent a date.
		if !strings.HasPrefix(o.Key, FilesPrefix) || o.LastModified.IsZero() || !o.LastModified.Before(now.Add(-KeepFiles)) {
			continue
		}
		if err := files.Delete(ctx, o.Key); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// PurgeLeads deletes leads, with their downloads, that were last in contact
// more than KeepLeadMonths ago.
func PurgeLeads(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int64, error) {
	return sqlc.New(pool).DeleteOldToolLeads(ctx, now.AddDate(0, -KeepLeadMonths, 0))
}
