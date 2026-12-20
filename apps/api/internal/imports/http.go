// Package imports moves a business's books from another accounting app or
// any spreadsheet into Notulen: upload XLSX/CSV files, detect a preset (or
// map columns by hand), preview with cell-level errors, commit as a
// background job, and undo.
//
// Records are created through each module's own Save*/Create functions, so
// they post journals, numbers, stock and audit entries exactly like the
// screens do; audit entries carry actor_type 'import'. Every created record
// is noted in import_records under a key from the source row, which makes a
// re-run a no-op and lets Undo void it.
package imports

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxUpload is the largest file accepted.
const MaxUpload = 20 << 20

func init() {
	app.Register(app.Module{Name: "imports", Mount: Mount})
	app.OnWorker(func(d *app.Deps) { jobs.Register(&CommitWorker{D: d}) })
	registerMCP()
}

// CommitArgs runs one import.
type CommitArgs struct {
	BusinessID uuid.UUID `json:"business_id"`
	ImportID   uuid.UUID `json:"import_id"`
}

func (CommitArgs) Kind() string { return "import_commit" }
func (CommitArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "heavy", MaxAttempts: 1}
}

// CommitWorker runs CommitArgs.
type CommitWorker struct {
	river.WorkerDefaults[CommitArgs]
	D *app.Deps
}

func (w *CommitWorker) Timeout(*river.Job[CommitArgs]) time.Duration { return time.Hour }

func (w *CommitWorker) Work(ctx context.Context, job *river.Job[CommitArgs]) error {
	return Commit(ctx, w.D.Pool, job.Args.BusinessID, job.Args.ImportID)
}

// Mount adds /imports.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := r.With(tenancy.Require(tenancy.ModImports, tenancy.View))
	create := r.With(tenancy.Require(tenancy.ModImports, tenancy.Create))
	view.Method("GET", "/imports/presets", httpjson.Handler(h.presets))
	view.Method("GET", "/imports", httpjson.Handler(h.list))
	create.Method("POST", "/imports", httpjson.Handler(h.create))
	view.Method("GET", "/imports/{id}", httpjson.Handler(h.get))
	create.Method("POST", "/imports/{id}/files", httpjson.Handler(h.addFile))
	create.Method("PUT", "/imports/{id}/mapping", httpjson.Handler(h.mapping))
	view.Method("GET", "/imports/{id}/preview", httpjson.Handler(h.preview))
	create.Method("POST", "/imports/{id}/commit", httpjson.Handler(h.commit))
	r.With(tenancy.Require(tenancy.ModImports, tenancy.Delete)).Method("POST", "/imports/{id}/undo", httpjson.Handler(h.undo))
	view.Method("GET", "/imports/{id}/log", httpjson.Handler(h.log))
}

type handlers struct{ d *app.Deps }

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

// PresetInfo describes a preset for the upload screen.
type PresetInfo struct {
	Preset
	Entities []string `json:"entities"`
}

// PresetList is the body of GET /imports/presets: every preset with the
// entities it creates, and the generic fields per entity for manual mapping.
func PresetList() map[string]any {
	out := []PresetInfo{}
	for _, p := range Presets {
		out = append(out, PresetInfo{Preset: p, Entities: order(p.ID)})
	}
	return map[string]any{"presets": out, "fields": generic}
}

func (h *handlers) presets(w http.ResponseWriter, r *http.Request) error {
	httpjson.OK(w, PresetList())
	return nil
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	out, err := List(r.Context(), h.d.Pool, 50)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	imp, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, imp)
	return nil
}

// readFiles reads every "file" part of a multipart upload.
func readFiles(w http.ResponseWriter, r *http.Request) ([]File, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*MaxUpload)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return nil, httpjson.BadRequest("bad_upload", "send the files as multipart fields named 'file' (max 20 MB each)")
	}
	var out []File
	for _, fh := range r.MultipartForm.File["file"] {
		if fh.Size > MaxUpload {
			return nil, httpjson.Invalid(map[string]string{"file": "too_large"})
		}
		f, err := fh.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, File{Name: fh.Filename, Data: data})
	}
	if len(out) == 0 {
		return nil, httpjson.Invalid(map[string]string{"file": "required"})
	}
	return out, nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	files, err := readFiles(w, r)
	if err != nil {
		return err
	}
	opts := Options{OpeningDate: r.FormValue("opening_date"), From: r.FormValue("from"), To: r.FormValue("to")}
	var imp Import
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		imp, err = Create(r.Context(), tx, r.FormValue("preset"), files, opts)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, imp)
	return nil
}

func (h *handlers) addFile(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	files, err := readFiles(w, r)
	if err != nil {
		return err
	}
	var imp Import
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		for _, f := range files {
			if imp, err = AddFile(r.Context(), tx, id, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, imp)
	return nil
}

// MappingReq is the body of PUT /imports/{id}/mapping.
type MappingReq struct {
	Preset  string       `json:"preset"`
	Sheets  []Assignment `json:"sheets"`
	Options *Options     `json:"options"`
}

func (h *handlers) mapping(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req MappingReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	var imp Import
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		imp, err = SetMapping(r.Context(), tx, id, req.Preset, req.Sheets, req.Options)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, imp)
	return nil
}

func (h *handlers) preview(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	p, err := RunPreview(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, p)
	return nil
}

// StartCommit queues an import (and runs it at once when there is no job
// queue, as in tests and single-process development).
func StartCommit(ctx context.Context, d *app.Deps, id uuid.UUID, opts *Options) (Import, error) {
	b := tenancy.From(ctx)
	var imp Import
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if imp, err = Queue(ctx, tx, id, opts); err != nil {
			return err
		}
		return d.Enqueue(ctx, tx, CommitArgs{BusinessID: b.ID, ImportID: id})
	})
	if err != nil {
		return imp, err
	}
	if d.Jobs == nil {
		if err := Commit(context.WithoutCancel(ctx), d.Pool, b.ID, id); err != nil {
			return imp, err
		}
	}
	return Get(ctx, d.Pool, id)
}

func (h *handlers) commit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		Options *Options `json:"options"`
	}
	if r.ContentLength > 0 {
		if err := httpjson.Decode(r, &req); err != nil {
			return err
		}
	}
	imp, err := StartCommit(r.Context(), h.d, id, req.Options)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if imp.Status == "queued" || imp.Status == "running" {
		status = http.StatusAccepted
	}
	httpjson.Write(w, status, imp)
	return nil
}

func (h *handlers) undo(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return Undo(r.Context(), tx, id) }); err != nil {
		return err
	}
	imp, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, imp)
	return nil
}

func (h *handlers) log(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	out, err := Log(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

// MCP tools: agents can follow an import, commit one a person uploaded and
// previewed, and undo it.
func registerMCP() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "list_imports", Module: tenancy.ModImports, Action: tenancy.View,
		Description: "List the latest data imports of the business with their status (uploaded, queued, running, committed, failed, undone) and per-entity counts."},
		func(ctx context.Context, d *app.Deps, _ struct{}) ([]Import, error) { return List(ctx, d.Pool, 20) }))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "get_import", Module: tenancy.ModImports, Action: tenancy.View,
		Description: "Get one data import with its sheet mapping, summary and log (errors and warnings with sheet, row and cell)."},
		func(ctx context.Context, d *app.Deps, in mcpImportID) (map[string]any, error) {
			imp, err := Get(ctx, d.Pool, in.ID)
			if err != nil {
				return nil, err
			}
			log, err := Log(ctx, d.Pool, in.ID)
			return map[string]any{"import": imp, "log": log}, err
		}))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "preview_import", Module: tenancy.ModImports, Action: tenancy.View,
		Description: "Dry-run an uploaded import: what would be created, and every problem with its sheet, row and cell. Changes nothing."},
		func(ctx context.Context, d *app.Deps, in mcpImportID) (Preview, error) {
			return RunPreview(ctx, d.Pool, in.ID)
		}))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "commit_import", Module: tenancy.ModImports, Action: tenancy.Create, Write: true,
		Description: "Commit an uploaded import (run preview_import first). Rows imported before are skipped. Waits up to 20 seconds for the import to finish and returns it committed (or failed, with the log); a longer import comes back running with next set: then poll get_import. Needs Notulen Pro."},
		func(ctx context.Context, d *app.Deps, in mcpCommit) (map[string]any, error) {
			var opts *Options
			if in.OpeningDate != "" || in.From != "" || in.To != "" || in.SkipInvalid {
				opts = &Options{OpeningDate: in.OpeningDate, From: in.From, To: in.To, SkipInvalid: in.SkipInvalid}
			}
			imp, err := StartCommit(ctx, d, in.ID, opts)
			if err != nil {
				return nil, err
			}
			imp, err = awaitCommit(ctx, d, imp, 20*time.Second)
			if err != nil {
				return nil, err
			}
			out := map[string]any{"import": imp}
			switch imp.Status {
			case "queued", "running":
				out["next"] = "still " + imp.Status + ": call get_import with this id until it is committed or failed"
			case "failed":
				if log, err := Log(ctx, d.Pool, imp.ID); err == nil {
					out["log"] = log
				}
			}
			return out, nil
		}))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "undo_import", Module: tenancy.ModImports, Action: tenancy.Delete, Write: true,
		Description: "Undo a committed import: void its documents, reverse its journals and remove the masters it created. Refused if anything it created was changed since. Needs Notulen Pro."},
		func(ctx context.Context, d *app.Deps, in mcpImportID) (Import, error) {
			if err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error { return Undo(ctx, tx, in.ID) }); err != nil {
				return Import{}, err
			}
			return Get(ctx, d.Pool, in.ID)
		}))
	registerUploadMCP()
}

// awaitCommit polls a queued import until the worker is done with it or the
// wait runs out, so an agent sees the result rather than "queued".
func awaitCommit(ctx context.Context, d *app.Deps, imp Import, wait time.Duration) (Import, error) {
	deadline := time.Now().Add(wait)
	for (imp.Status == "queued" || imp.Status == "running") && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return imp, nil
		case <-time.After(500 * time.Millisecond):
		}
		next, err := Get(ctx, d.Pool, imp.ID)
		if err != nil {
			return imp, err
		}
		imp = next
	}
	return imp, nil
}

type mcpImportID struct {
	ID uuid.UUID `json:"id" jsonschema:"Import id"`
}

type mcpCommit struct {
	ID          uuid.UUID `json:"id" jsonschema:"Import id"`
	OpeningDate string    `json:"opening_date,omitempty" jsonschema:"Cut-over date YYYY-MM-DD for opening balances without a date of their own"`
	From        string    `json:"from,omitempty" jsonschema:"Only documents dated on or after YYYY-MM-DD"`
	To          string    `json:"to,omitempty" jsonschema:"Only documents dated on or before YYYY-MM-DD"`
	SkipInvalid bool      `json:"skip_invalid,omitempty" jsonschema:"Commit the readable rows even if some rows cannot be read"`
}
