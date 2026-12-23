package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	email.Templates["export_ready"] = map[string]email.Template{
		"id": {Subject: "Ekspor data {{.Business}} sudah siap",
			Body: `<p>Halo {{.Name}},</p><p>Ekspor lengkap data <b>{{.Business}}</b> sudah selesai ({{.Size}}). Unduh dari halaman Cadangan &amp; ekspor; tautan unduhan berlaku singkat dan dibuat ulang setiap kali halaman dibuka.</p>{{button .URL "Buka cadangan & ekspor"}}`,
			Text: "Halo {{.Name}},\n\nEkspor lengkap data {{.Business}} sudah selesai ({{.Size}}). Unduh di: {{.URL}}"},
		"en": {Subject: "Your {{.Business}} data export is ready",
			Body: `<p>Hi {{.Name}},</p><p>The full data export of <b>{{.Business}}</b> is ready ({{.Size}}). Download it from Backup &amp; export; download links are short-lived and made fresh each time you open the page.</p>{{button .URL "Open backup & export"}}`,
			Text: "Hi {{.Name}},\n\nThe full data export of {{.Business}} is ready ({{.Size}}). Download it at: {{.URL}}"},
	}
	app.Register(app.Module{Name: "backup", Mount: Mount})
	app.OnWorker(func(d *app.Deps) {
		jobs.Register(&ExportWorker{D: d})
		jobs.Register(&PlatformBackupWorker{D: d})
		if d.Cfg.BackupEnabled {
			jobs.RegisterDaily(jobs.Daily{Hour: 2, Within: 24 * time.Hour, Args: func() river.JobArgs { return PlatformBackupArgs{} }})
		}
	})
}

// Export is a row of data_exports.
type Export struct {
	ID          uuid.UUID        `json:"id"`
	Status      string           `json:"status"` // queued, running, ready, failed
	SizeBytes   int64            `json:"size_bytes"`
	Counts      map[string]int64 `json:"counts"`
	Error       string           `json:"error"`
	RequestedBy *uuid.UUID       `json:"requested_by"`
	CreatedAt   time.Time        `json:"created_at"`
	FinishedAt  *time.Time       `json:"finished_at"`
	URL         string           `json:"url,omitempty"` // presigned download, ready exports only
	objectKey   string
}

// ExportArgs builds one export.
type ExportArgs struct {
	ExportID uuid.UUID `json:"export_id"`
}

func (ExportArgs) Kind() string { return "business_export" }
func (ExportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "heavy", MaxAttempts: 3}
}

// ExportWorker runs ExportArgs.
type ExportWorker struct {
	river.WorkerDefaults[ExportArgs]
	D *app.Deps
}

func (w *ExportWorker) Timeout(*river.Job[ExportArgs]) time.Duration { return 30 * time.Minute }

func (w *ExportWorker) Work(ctx context.Context, job *river.Job[ExportArgs]) error {
	return RunExport(ctx, w.D, files(w.D), job.Args.ExportID)
}

func files(d *app.Deps) Blobs {
	if d.Files == nil {
		return nil
	}
	return d.Files
}

// Mount adds /exports.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	r.With(tenancy.Require(tenancy.ModBackups, tenancy.Create)).Method("POST", "/exports", httpjson.Handler(h.create))
	r.With(tenancy.Require(tenancy.ModBackups, tenancy.View)).Method("GET", "/exports", httpjson.Handler(h.list))
	r.With(tenancy.Require(tenancy.ModBackups, tenancy.View)).Method("GET", "/exports/{id}", httpjson.Handler(h.get))
}

type handlers struct{ d *app.Deps }

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	if h.d.Files == nil {
		return httpjson.NewError(http.StatusServiceUnavailable, "storage_unavailable", "file storage is not configured")
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	var id uuid.UUID
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		var running bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM data_exports WHERE business_id = $1 AND status IN ('queued','running') AND created_at > now() - interval '1 hour')`, b.ID).Scan(&running); err != nil {
			return err
		}
		if running {
			return httpjson.Conflict("export_in_progress", "an export is already being prepared")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO data_exports (business_id, requested_by) VALUES ($1, $2) RETURNING id`, b.ID, userPtr(b)).Scan(&id); err != nil {
			return err
		}
		if err := h.d.Enqueue(ctx, tx, ExportArgs{ExportID: id}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "export", Entity: "business", EntityID: b.ID, Summary: "Ekspor data lengkap"})
	})
	if err != nil {
		return err
	}
	if h.d.Jobs == nil {
		// No queue (tests, single-process dev): build it now.
		if err := RunExport(context.WithoutCancel(ctx), h.d, files(h.d), id); err != nil {
			return err
		}
	}
	e, err := h.load(ctx, id)
	if err != nil {
		return err
	}
	httpjson.Created(w, e)
	return nil
}

func userPtr(b tenancy.Business) *uuid.UUID {
	if b.UserID == uuid.Nil {
		return nil
	}
	return &b.UserID
}

const exportCols = `id, status, size_bytes, counts, error, requested_by, created_at, finished_at, object_key`

func scanExport(row pgx.Row) (Export, error) {
	var e Export
	var counts []byte
	err := row.Scan(&e.ID, &e.Status, &e.SizeBytes, &counts, &e.Error, &e.RequestedBy, &e.CreatedAt, &e.FinishedAt, &e.objectKey)
	e.Counts = map[string]int64{}
	_ = json.Unmarshal(counts, &e.Counts)
	return e, err
}

func (h *handlers) withURL(ctx context.Context, e *Export) {
	if e.Status == "ready" && e.objectKey != "" && h.d.Files != nil {
		name := fmt.Sprintf("notulen-export-%s.zip", e.CreatedAt.In(time.FixedZone("WIB", 7*3600)).Format("20060102-1504"))
		if u, err := h.d.Files.PresignGet(ctx, e.objectKey, name, time.Hour); err == nil {
			e.URL = u
		}
	}
}

func (h *handlers) load(ctx context.Context, id uuid.UUID) (Export, error) {
	e, err := scanExport(h.d.Pool.QueryRow(ctx, `SELECT `+exportCols+` FROM data_exports WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id))
	if dbx.IsNoRows(err) {
		return e, httpjson.ErrNotFound
	}
	if err != nil {
		return e, err
	}
	h.withURL(ctx, &e)
	return e, nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	e, err := h.load(r.Context(), id)
	if err != nil {
		return err
	}
	httpjson.OK(w, e)
	return nil
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	rows, err := h.d.Pool.Query(ctx, `SELECT `+exportCols+` FROM data_exports WHERE business_id = $1 ORDER BY created_at DESC LIMIT 50`, tenancy.From(ctx).ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Export{}
	for rows.Next() {
		e, err := scanExport(rows)
		if err != nil {
			return err
		}
		h.withURL(ctx, &e)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

// RunExport builds export id, stores it at b/<business>/exports/<id>.zip and
// emails the owners and the requester. A failure is recorded on the row.
func RunExport(ctx context.Context, d *app.Deps, store Blobs, id uuid.UUID) error {
	var bizID uuid.UUID
	var status string
	if err := d.Pool.QueryRow(ctx, `SELECT business_id, status FROM data_exports WHERE id = $1`, id).Scan(&bizID, &status); err != nil {
		if dbx.IsNoRows(err) {
			return nil
		}
		return err
	}
	if status == "ready" {
		return nil
	}
	if store == nil {
		_, err := d.Pool.Exec(ctx, `UPDATE data_exports SET status = 'failed', error = 'storage not configured', finished_at = now() WHERE id = $1`, id)
		return err
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE data_exports SET status = 'running', error = '' WHERE id = $1`, id); err != nil {
		return err
	}
	fail := func(err error) error {
		d.Log.Error("export failed", "export_id", id, "err", err)
		_, uerr := d.Pool.Exec(context.WithoutCancel(ctx), `UPDATE data_exports SET status = 'failed', error = $2, finished_at = now() WHERE id = $1`, id, err.Error())
		if uerr != nil {
			return uerr
		}
		return nil
	}
	var path string
	var m Manifest
	err := pgx.BeginTxFunc(ctx, d.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		path, m, err = ExportToFile(ctx, tx, store, bizID)
		return err
	})
	if err != nil {
		return fail(err)
	}
	defer os.Remove(path)
	f, err := os.Open(path)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return fail(err)
	}
	key := fmt.Sprintf("b/%s/exports/%s.zip", bizID, id)
	if _, err := store.Put(ctx, key, f, st.Size(), "application/zip"); err != nil {
		return fail(err)
	}
	counts, _ := json.Marshal(m.Counts)
	d.Log.Info("export ready", "export_id", id, "business_id", bizID, "bytes", st.Size(), "tables", len(m.Counts))
	return dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE data_exports SET status = 'ready', object_key = $2, size_bytes = $3, counts = $4, finished_at = now() WHERE id = $1`,
			id, key, st.Size(), counts); err != nil {
			return err
		}
		return notifyReady(ctx, d, tx, bizID, id, st.Size())
	})
}

func notifyReady(ctx context.Context, d *app.Deps, tx pgx.Tx, bizID, exportID uuid.UUID, size int64) error {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u.email, u.name, b.name, b.locale
		FROM businesses b JOIN users u ON u.id IN (
			SELECT user_id FROM memberships WHERE business_id = b.id AND role = 'owner'
			UNION SELECT requested_by FROM data_exports WHERE id = $2 AND requested_by IS NOT NULL)
		WHERE b.id = $1`, bizID, exportID)
	if err != nil {
		return err
	}
	type to struct{ email, name, biz, locale string }
	var list []to
	for rows.Next() {
		var t to
		if err := rows.Scan(&t.email, &t.name, &t.biz, &t.locale); err != nil {
			rows.Close()
			return err
		}
		list = append(list, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range list {
		msg, err := email.Render("export_ready", t.locale, map[string]any{
			"Name": t.name, "Business": t.biz, "Size": humanSize(size),
			"URL": fmt.Sprintf("%s/b/%s/settings/backup", d.Cfg.AppBaseURL, bizID),
		}, "")
		if err != nil {
			return err
		}
		// Account mail about Notulen itself: never counted as customer email.
		if err := d.SendEmail(ctx, tx, email.Message{Sender: email.SenderNotifications, To: []string{t.email},
			Subject: msg.Subject, HTML: msg.HTML, Text: msg.Text, MessageID: "export-" + exportID.String() + "-" + t.email}); err != nil {
			return err
		}
	}
	return nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
