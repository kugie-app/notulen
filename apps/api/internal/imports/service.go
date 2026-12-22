package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/assets"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxIssues caps the issues a preview returns.
const MaxIssues = 1000

// Import is a row of imports.
type Import struct {
	ID          uuid.UUID    `json:"id"`
	Preset      string       `json:"preset"`
	Status      string       `json:"status"` // uploaded, queued, running, committed, failed, undone
	Sheets      []Assignment `json:"sheets"`
	Options     Options      `json:"options"`
	Summary     Summary      `json:"summary"`
	Error       string       `json:"error"`
	Files       []string     `json:"files"`
	CreatedBy   *uuid.UUID   `json:"created_by"`
	CreatedAt   time.Time    `json:"created_at"`
	CommittedAt *time.Time   `json:"committed_at"`
	UndoneAt    *time.Time   `json:"undone_at"`
	businessID  uuid.UUID
}

// File is an uploaded file.
type File struct {
	Name string
	Data []byte
}

// Create stores an upload for the business in ctx and detects what each
// sheet holds. preset may be "" (detect from the headers).
func Create(ctx context.Context, q dbx.Querier, preset string, files []File, opts Options) (Import, error) {
	b := tenancy.From(ctx)
	if preset != "" {
		if _, ok := PresetByID(preset); !ok {
			return Import{}, httpjson.Invalid(map[string]string{"preset": "unknown_preset"})
		}
	}
	if len(files) == 0 {
		return Import{}, httpjson.Invalid(map[string]string{"file": "required"})
	}
	if _, err := newExecutor(ctx, uuid.Nil, opts); err != nil {
		return Import{}, err
	}
	var by *uuid.UUID
	if b.UserID != uuid.Nil {
		by = &b.UserID
	}
	optJSON, _ := json.Marshal(opts)
	var id uuid.UUID
	if err := q.QueryRow(ctx, `INSERT INTO imports (business_id, preset, options, created_by) VALUES ($1,$2,$3,$4) RETURNING id`,
		b.ID, preset, optJSON, by).Scan(&id); err != nil {
		return Import{}, err
	}
	for _, f := range files {
		if err := addFile(ctx, q, b.ID, id, f); err != nil {
			return Import{}, err
		}
	}
	imp, err := Get(ctx, q, id)
	if err != nil {
		return imp, err
	}
	if err := Redetect(ctx, q, &imp); err != nil {
		return imp, err
	}
	return imp, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "import", EntityID: id, Summary: "Unggah impor " + strings.Join(imp.Files, ", ")})
}

// AddFile adds another file to an import that is not committed yet.
func AddFile(ctx context.Context, q dbx.Querier, id uuid.UUID, f File) (Import, error) {
	imp, err := Get(ctx, q, id)
	if err != nil {
		return imp, err
	}
	if imp.Status != "uploaded" && imp.Status != "failed" {
		return imp, httpjson.Conflict("import_started", "files can only be added before the import is committed")
	}
	if err := addFile(ctx, q, imp.businessID, id, f); err != nil {
		return imp, err
	}
	imp, err = Get(ctx, q, id)
	if err != nil {
		return imp, err
	}
	return imp, Redetect(ctx, q, &imp)
}

func addFile(ctx context.Context, q dbx.Querier, biz, id uuid.UUID, f File) error {
	if _, err := ReadFile(f.Name, f.Data); err != nil {
		return httpjson.Invalid(map[string]string{"file": err.Error()})
	}
	_, err := q.Exec(ctx, `INSERT INTO import_files (business_id, import_id, file_no, name, data)
		VALUES ($1, $2, (SELECT COALESCE(max(file_no), 0) + 1 FROM import_files WHERE import_id = $2), $3, $4)`, biz, id, f.Name, f.Data)
	return err
}

// Redetect assigns every sheet not assigned yet to an entity.
func Redetect(ctx context.Context, q dbx.Querier, imp *Import) error {
	files, err := loadFiles(ctx, q, imp.ID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, a := range imp.Sheets {
		have[fmt.Sprintf("%d\x00%s", a.FileNo, a.Sheet)] = true
	}
	for _, f := range files {
		for _, sh := range f.sheets {
			if have[fmt.Sprintf("%d\x00%s", f.no, sh.Name)] {
				continue
			}
			a := Assignment{FileNo: f.no, File: f.name, Sheet: sh.Name}
			if s, ok := Detect(imp.Preset, sh); ok {
				a.SpecID, a.Entity = s.ID, s.Entity
				if imp.Preset == "" {
					imp.Preset = s.Preset
				}
				_, _, a = Parse(sh, s, a)
			}
			withGuessedHeaders(&a, sh)
			imp.Sheets = append(imp.Sheets, a)
		}
	}
	return saveSheets(ctx, q, imp)
}

func saveSheets(ctx context.Context, q dbx.Querier, imp *Import) error {
	js, _ := json.Marshal(imp.Sheets)
	opts, _ := json.Marshal(imp.Options)
	_, err := q.Exec(ctx, `UPDATE imports SET sheets = $2, preset = $3, options = $4, updated_at = now() WHERE id = $1`, imp.ID, js, imp.Preset, opts)
	return err
}

// SetMapping replaces the sheet assignments (entity and column overrides)
// and options of an import that is not committed yet.
func SetMapping(ctx context.Context, q dbx.Querier, id uuid.UUID, preset string, sheets []Assignment, opts *Options) (Import, error) {
	imp, err := Get(ctx, q, id)
	if err != nil {
		return imp, err
	}
	if imp.Status != "uploaded" && imp.Status != "failed" {
		return imp, httpjson.Conflict("import_started", "the mapping can only change before the import is committed")
	}
	if preset != "" {
		if _, ok := PresetByID(preset); !ok {
			return imp, httpjson.Invalid(map[string]string{"preset": "unknown_preset"})
		}
		imp.Preset = preset
	}
	if opts != nil {
		if _, err := newExecutor(ctx, uuid.Nil, *opts); err != nil {
			return imp, err
		}
		imp.Options = *opts
	}
	if sheets != nil {
		files, err := loadFiles(ctx, q, id)
		if err != nil {
			return imp, err
		}
		for i, a := range sheets {
			if a.Entity == "" {
				if sh, ok := findSheet(files, a.FileNo, a.Sheet); ok {
					a.Headers, a.Rows = nil, 0
					withGuessedHeaders(&a, sh)
					sheets[i] = a
				}
				continue
			}
			if _, ok := entityHandlers[a.Entity]; !ok {
				return imp, httpjson.Invalid(map[string]string{fmt.Sprintf("sheets.%d.entity", i): "unknown_entity"})
			}
			s, ok := specFor(imp.Preset, a.Entity, a.SpecID)
			if !ok || s.Entity != a.Entity {
				s, ok = specFor(GenericPreset.ID, a.Entity, "")
			}
			if !ok {
				return imp, httpjson.Invalid(map[string]string{fmt.Sprintf("sheets.%d.entity", i): "unknown_entity"})
			}
			sh, ok := findSheet(files, a.FileNo, a.Sheet)
			if !ok {
				return imp, httpjson.Invalid(map[string]string{fmt.Sprintf("sheets.%d.sheet", i): "not_found"})
			}
			a.SpecID, a.File = s.ID, sh.File
			_, _, sheets[i] = Parse(sh, s, a)
			withGuessedHeaders(&sheets[i], sh)
		}
		imp.Sheets = sheets
	}
	return imp, saveSheets(ctx, q, &imp)
}

// Get loads an import of the business in ctx.
func Get(ctx context.Context, q dbx.Querier, id uuid.UUID) (Import, error) {
	b := tenancy.From(ctx)
	imp, err := scanImport(q.QueryRow(ctx, importSelect+` WHERE i.business_id = $1 AND i.id = $2`, b.ID, id))
	if dbx.IsNoRows(err) {
		return imp, httpjson.ErrNotFound
	}
	return imp, err
}

// List returns the latest imports of the business in ctx.
func List(ctx context.Context, q dbx.Querier, limit int) ([]Import, error) {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, importSelect+` WHERE i.business_id = $1 ORDER BY i.created_at DESC LIMIT $2`, b.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Import{}
	for rows.Next() {
		imp, err := scanImport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, imp)
	}
	return out, rows.Err()
}

const importSelect = `SELECT i.id, i.business_id, i.preset, i.status, i.sheets, i.options, i.summary, i.error, i.created_by, i.created_at,
	i.committed_at, i.undone_at, COALESCE((SELECT array_agg(f.name ORDER BY f.file_no) FROM import_files f WHERE f.import_id = i.id), '{}')
	FROM imports i`

func scanImport(row pgx.Row) (Import, error) {
	var imp Import
	var sheets, opts, sum []byte
	err := row.Scan(&imp.ID, &imp.businessID, &imp.Preset, &imp.Status, &sheets, &opts, &sum, &imp.Error, &imp.CreatedBy, &imp.CreatedAt,
		&imp.CommittedAt, &imp.UndoneAt, &imp.Files)
	if err != nil {
		return imp, err
	}
	_ = json.Unmarshal(sheets, &imp.Sheets)
	_ = json.Unmarshal(opts, &imp.Options)
	_ = json.Unmarshal(sum, &imp.Summary)
	if imp.Sheets == nil {
		imp.Sheets = []Assignment{}
	}
	return imp, nil
}

type loadedFile struct {
	no     int
	name   string
	sheets []Sheet
}

func loadFiles(ctx context.Context, q dbx.Querier, id uuid.UUID) ([]loadedFile, error) {
	rows, err := q.Query(ctx, `SELECT file_no, name, data FROM import_files WHERE import_id = $1 ORDER BY file_no`, id)
	if err != nil {
		return nil, err
	}
	type raw struct {
		no   int
		name string
		data []byte
	}
	var raws []raw
	for rows.Next() {
		var r raw
		if err := rows.Scan(&r.no, &r.name, &r.data); err != nil {
			rows.Close()
			return nil, err
		}
		raws = append(raws, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []loadedFile
	for _, r := range raws {
		sheets, err := ReadFile(r.name, r.data)
		if err != nil {
			return nil, err
		}
		out = append(out, loadedFile{no: r.no, name: r.name, sheets: sheets})
	}
	return out, nil
}

func findSheet(files []loadedFile, no int, name string) (Sheet, bool) {
	for _, f := range files {
		if f.no != no {
			continue
		}
		for _, s := range f.sheets {
			if s.Name == name {
				return s, true
			}
		}
	}
	return Sheet{}, false
}

// plan parses every assigned sheet into records grouped by entity.
func plan(ctx context.Context, q dbx.Querier, imp Import) (map[string][]Record, map[string]string, []Issue, error) {
	files, err := loadFiles(ctx, q, imp.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	byEntity := map[string][]Record{}
	orders := map[string]string{}
	var issues []Issue
	for _, a := range imp.Sheets {
		if a.Entity == "" {
			continue
		}
		sh, ok := findSheet(files, a.FileNo, a.Sheet)
		if !ok {
			continue
		}
		s, ok := specFor(imp.Preset, a.Entity, a.SpecID)
		if !ok || s.Entity != a.Entity {
			s, ok = specFor(GenericPreset.ID, a.Entity, "")
		}
		if !ok {
			continue
		}
		recs, is, a2 := Parse(sh, s, a)
		orders[sh.File+"\x00"+sh.Name] = a2.DateOrder
		issues = append(issues, is...)
		byEntity[s.Entity] = append(byEntity[s.Entity], recs...)
	}
	if recs := byEntity[EntAccount]; len(recs) > 0 {
		byEntity[EntAccount] = sortParentsFirst(recs)
	}
	return byEntity, orders, issues, nil
}

func order(preset string) []string {
	p, ok := PresetByID(preset)
	if !ok {
		p = GenericPreset
	}
	out := append([]string{}, p.Order...)
	seen := map[string]bool{}
	for _, e := range out {
		seen[e] = true
	}
	var rest []string
	for e := range entityHandlers {
		if !seen[e] {
			rest = append(rest, e)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// Preview is a dry run: every row goes through the same code as a commit in
// a transaction that is rolled back, so it reports the same problems.
type Preview struct {
	Summary Summary       `json:"summary"`
	Issues  []Issue       `json:"issues"`
	Sheets  []SheetSample `json:"sheets"`
}

// SheetSample shows the first records read from a sheet.
type SheetSample struct {
	Assignment
	Sample []map[string]string `json:"sample"`
}

// RunPreview dry-runs an import for the business (and user) in ctx.
func RunPreview(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) (Preview, error) {
	var out Preview
	imp, err := Get(ctx, pool, id)
	if err != nil {
		return out, err
	}
	byEntity, orders, issues, err := plan(ctx, pool, imp)
	if err != nil {
		return out, err
	}
	x, err := newExecutor(audit.AsImport(ctx), imp.ID, imp.Options)
	if err != nil {
		return out, err
	}
	x.dateOrders = orders
	tx, err := pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	x.q = tx
	for _, e := range order(imp.Preset) {
		if err := x.run(tx, byEntity[e]); err != nil {
			return out, err
		}
	}
	out.Summary = x.sum
	out.Summary.Errors += len(issues)
	out.Issues = append(issues, x.issues...)
	if len(out.Issues) > MaxIssues {
		out.Issues = out.Issues[:MaxIssues]
	}
	for _, a := range imp.Sheets {
		ss := SheetSample{Assignment: a, Sample: []map[string]string{}}
		for _, r := range byEntity[a.Entity] {
			if r.Sheet != a.Sheet || len(ss.Sample) >= 5 {
				continue
			}
			m := map[string]string{}
			for k, v := range r.F {
				m[k] = v.V
			}
			if n := len(r.Lines) + len(r.Expenses); n > 0 {
				m["_lines"] = fmt.Sprint(n)
			}
			ss.Sample = append(ss.Sample, m)
		}
		out.Sheets = append(out.Sheets, ss)
	}
	return out, nil
}

// Queue marks an import for commit. Unless skipInvalid, a file with rows the
// parser could not read is refused (run the preview for the details).
func Queue(ctx context.Context, q dbx.Querier, id uuid.UUID, opts *Options) (Import, error) {
	imp, err := Get(ctx, q, id)
	if err != nil {
		return imp, err
	}
	switch imp.Status {
	case "uploaded", "failed", "committed":
	default:
		return imp, httpjson.Conflict("import_"+imp.Status, "this import is "+imp.Status)
	}
	if opts != nil {
		if _, err := newExecutor(ctx, uuid.Nil, *opts); err != nil {
			return imp, err
		}
		imp.Options = *opts
	}
	assigned := false
	for _, a := range imp.Sheets {
		assigned = assigned || a.Entity != ""
	}
	if !assigned {
		return imp, httpjson.Conflict("nothing_to_import", "no sheet is mapped to anything to import")
	}
	_, _, issues, err := plan(ctx, q, imp)
	if err != nil {
		return imp, err
	}
	if len(issues) > 0 && !imp.Options.SkipInvalid {
		return imp, httpjson.Conflict("file_has_errors", fmt.Sprintf("%d rows cannot be read; fix the file or commit with skip_invalid", len(issues)))
	}
	optJSON, _ := json.Marshal(imp.Options)
	if _, err := q.Exec(ctx, `UPDATE imports SET status = 'queued', options = $2, error = '', summary = '{}'::jsonb, updated_at = now() WHERE id = $1`, id, optJSON); err != nil {
		return imp, err
	}
	imp.Status, imp.Summary = "queued", Summary{}
	return imp, audit.Record(ctx, q, audit.Entry{Action: "commit", Entity: "import", EntityID: id, Summary: "Jalankan impor " + strings.Join(imp.Files, ", ")})
}

// ErrBusy means another commit of the business is running.
var ErrBusy = errors.New("imports: another import of this business is running")

// Commit runs a queued import: each entity in dependency order, in
// transactions of BatchSize rows with a savepoint per row. Rows that fail
// are logged and skipped; rows imported before (by any import that was not
// undone) are skipped, so running it again changes nothing.
func Commit(ctx context.Context, pool *pgxpool.Pool, businessID, id uuid.UUID) error {
	var createdBy *uuid.UUID
	if err := pool.QueryRow(ctx, `UPDATE imports SET status = 'running', updated_at = now() WHERE business_id = $1 AND id = $2 AND status IN ('queued','running')
		RETURNING created_by`, businessID, id).Scan(&createdBy); err != nil {
		if dbx.IsNoRows(err) {
			return nil // undone or committed meanwhile
		}
		return err
	}
	if createdBy == nil {
		return complete(ctx, pool, id, nil, Summary{}, errors.New("the user who uploaded this import no longer exists"))
	}
	b, err := tenancy.Load(ctx, pool, businessID, *createdBy)
	if err != nil {
		return complete(ctx, pool, id, nil, Summary{}, fmt.Errorf("the uploader is no longer a member of this business: %w", err))
	}
	ctx = audit.AsImport(tenancy.With(ctx, b))
	imp, err := Get(ctx, pool, id)
	if err != nil {
		return err
	}
	byEntity, orders, issues, err := plan(ctx, pool, imp)
	if err != nil {
		return complete(ctx, pool, id, nil, Summary{}, err)
	}
	x, err := newExecutor(ctx, id, imp.Options)
	if err != nil {
		return complete(ctx, pool, id, nil, Summary{}, err)
	}
	x.dateOrders = orders
	for _, e := range order(imp.Preset) {
		recs := byEntity[e]
		for i := 0; i < len(recs); i += BatchSize {
			j := min(i+BatchSize, len(recs))
			err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
				// One import per business at a time.
				if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('import:' || $1::text))`, businessID); err != nil {
					return err
				}
				x.q = tx
				return x.run(tx, recs[i:j])
			})
			if err != nil {
				x.sum.Errors += len(issues)
				return complete(ctx, pool, id, append(issues, x.issues...), x.sum, err)
			}
		}
	}
	x.sum.Errors += len(issues)
	return complete(ctx, pool, id, append(issues, x.issues...), x.sum, nil)
}

// complete writes the log and the outcome.
func complete(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID, issues []Issue, sum Summary, runErr error) error {
	ctx = context.WithoutCancel(ctx)
	return dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var biz uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT business_id FROM imports WHERE id = $1`, id).Scan(&biz); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM import_log WHERE import_id = $1`, id); err != nil {
			return err
		}
		if len(issues) > MaxIssues*5 {
			issues = issues[:MaxIssues*5]
		}
		rows := make([][]any, 0, len(issues))
		for _, is := range issues {
			sheet := is.Sheet
			if is.File != "" && is.File != is.Sheet {
				sheet = is.File + " / " + is.Sheet
			}
			rows = append(rows, []any{biz, id, is.Level, sheet, is.Row, is.Cell, is.Code, is.Message})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"import_log"}, []string{"business_id", "import_id", "level", "sheet", "row_no", "cell", "code", "message"},
			pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		js, _ := json.Marshal(sum)
		if runErr != nil {
			_, err := tx.Exec(ctx, `UPDATE imports SET status = 'failed', summary = $2, error = $3, updated_at = now() WHERE id = $1`, id, js, runErr.Error())
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE imports SET status = 'committed', summary = $2, error = '', committed_at = COALESCE(committed_at, now()), updated_at = now() WHERE id = $1`, id, js)
		return err
	})
}

// LogEntry is a row of import_log.
type LogEntry struct {
	Level   string    `json:"level"`
	Sheet   string    `json:"sheet"`
	Row     int       `json:"row"`
	Cell    string    `json:"cell"`
	Code    string    `json:"code"`
	Message string    `json:"message"`
	At      time.Time `json:"created_at"`
}

// Log returns an import's log.
func Log(ctx context.Context, q dbx.Querier, id uuid.UUID) ([]LogEntry, error) {
	if _, err := Get(ctx, q, id); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT level, sheet, row_no, cell, code, message, created_at FROM import_log WHERE import_id = $1 ORDER BY id LIMIT 5000`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var e LogEntry
		if err := rows.Scan(&e.Level, &e.Sheet, &e.Row, &e.Cell, &e.Code, &e.Message, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Undo voids, reverses or removes everything an import created, newest
// first, in one transaction. It refuses when anyone changed one of those
// records since (an audit entry not written by an importer), or when a
// later document depends on them (e.g. a payment entered by hand).
func Undo(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	imp, err := Get(ctx, q, id)
	if err != nil {
		return err
	}
	if imp.Status != "committed" && imp.Status != "failed" {
		return httpjson.Conflict("import_"+imp.Status, "only a committed import can be undone")
	}
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('import:' || $1::text))`, b.ID); err != nil {
		return err
	}
	var changed int
	var what string
	if err := q.QueryRow(ctx, `
		SELECT count(*), COALESCE(min(l.entity || ' ' || l.summary), '') FROM audit_log l
		WHERE l.business_id = $1 AND l.actor_type <> 'import'
		  AND l.entity_id IN (SELECT entity_id FROM import_records WHERE import_id = $2)`, b.ID, id).Scan(&changed, &what); err != nil {
		return err
	}
	if changed > 0 {
		return httpjson.Conflict("changed_since_import", "records from this import were changed afterwards ("+strings.TrimSpace(what)+"); undo those changes first")
	}
	rows, err := q.Query(ctx, `SELECT entity, entity_id FROM import_records WHERE import_id = $1 ORDER BY seq DESC`, id)
	if err != nil {
		return err
	}
	type rec struct {
		entity string
		id     uuid.UUID
	}
	var recs []rec
	for rows.Next() {
		var r rec
		if err := rows.Scan(&r.entity, &r.id); err != nil {
			rows.Close()
			return err
		}
		recs = append(recs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	ictx := audit.AsImport(ctx)
	for _, r := range recs {
		if err := undoOne(ictx, q, b.ID, r.entity, r.id); err != nil {
			var he *httpjson.Error
			if errors.As(err, &he) {
				return httpjson.Conflict(he.Code, "cannot undo "+r.entity+": "+he.Message)
			}
			return fmt.Errorf("undo %s %s: %w", r.entity, r.id, err)
		}
	}
	if _, err := q.Exec(ctx, `UPDATE imports SET status = 'undone', undone_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "undo", Entity: "import", EntityID: id, Summary: "Batalkan impor " + strings.Join(imp.Files, ", ")})
}

func undoOne(ctx context.Context, q dbx.Querier, biz uuid.UUID, entity string, id uuid.UUID) error {
	switch entity {
	case "sales_payment":
		return sales.VoidPayment(ctx, q, id)
	case "purchase_payment":
		return purchases.VoidPayment(ctx, q, id)
	case "sales_invoice", "contact_opening_ar":
		return sales.VoidInvoice(ctx, q, id)
	case "purchase_bill", "contact_opening_ap":
		return purchases.VoidBill(ctx, q, id)
	case "journal", "account_opening":
		_, err := ledger.ReverseManual(ctx, q, id, nil)
		return err
	case "asset":
		return assets.DeleteAsset(ctx, q, id)
	case "item_opening", "stock":
		return inventory.VoidAdjustment(ctx, q, id)
	case "account":
		return removeMaster(ctx, q, biz, "accounts", "account", id, `SELECT EXISTS (SELECT 1 FROM journal_lines WHERE business_id = $1 AND account_id = $2)`)
	case "contact":
		return removeMaster(ctx, q, biz, "contacts", "contact", id, `SELECT EXISTS (SELECT 1 FROM journal_lines WHERE business_id = $1 AND contact_id = $2)
			OR EXISTS (SELECT 1 FROM sales_invoices WHERE business_id = $1 AND contact_id = $2)
			OR EXISTS (SELECT 1 FROM purchase_bills WHERE business_id = $1 AND supplier_id = $2)`)
	case "item":
		return removeMaster(ctx, q, biz, "items", "item", id, `SELECT EXISTS (SELECT 1 FROM stock_moves WHERE business_id = $1 AND item_id = $2)
			OR EXISTS (SELECT 1 FROM sales_invoice_lines WHERE business_id = $1 AND item_id = $2)
			OR EXISTS (SELECT 1 FROM purchase_bill_lines WHERE business_id = $1 AND item_id = $2)`)
	case "unit", "item_category", "warehouse", "asset_category":
		table := map[string]string{"unit": "units", "item_category": "item_categories", "warehouse": "warehouses", "asset_category": "asset_categories"}[entity]
		return tryDelete(ctx, q, biz, table, entity, id)
	}
	return nil
}

// removeMaster deletes a master the import created, or archives it when
// history (now voided) still points at it.
func removeMaster(ctx context.Context, q dbx.Querier, biz uuid.UUID, table, entity string, id uuid.UUID, usedSQL string) error {
	var used bool
	if err := q.QueryRow(ctx, usedSQL, biz, id).Scan(&used); err != nil {
		return err
	}
	if !used {
		if err := tryDelete(ctx, q, biz, table, entity, id); err != nil {
			return err
		}
		var still bool
		_ = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1)`, id).Scan(&still)
		if !still {
			return nil
		}
	}
	if _, err := q.Exec(ctx, `UPDATE `+table+` SET is_archived = true WHERE business_id = $1 AND id = $2`, biz, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "archive", Entity: entity, EntityID: id, Summary: "Diarsipkan saat impor dibatalkan"})
}

// tryDelete deletes a row inside a savepoint; a row still referenced stays.
func tryDelete(ctx context.Context, q dbx.Querier, biz uuid.UUID, table, entity string, id uuid.UUID) error {
	tx, ok := q.(pgx.Tx)
	if !ok {
		return errors.New("imports: undo needs a transaction")
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err := sp.Exec(ctx, `DELETE FROM `+table+` WHERE business_id = $1 AND id = $2`, biz, id); err != nil {
		return sp.Rollback(ctx)
	}
	if err := audit.Record(ctx, sp, audit.Entry{Action: "delete", Entity: entity, EntityID: id, Summary: "Dihapus saat impor dibatalkan"}); err != nil {
		_ = sp.Rollback(ctx)
		return err
	}
	return sp.Commit(ctx)
}

// withGuessedHeaders fills Headers and Rows for a sheet no spec could read,
// so the mapping screen can offer its columns: the title row is taken to be
// the first of the first 10 rows with the most filled cells.
func withGuessedHeaders(a *Assignment, sh Sheet) {
	if len(a.Headers) > 0 {
		return
	}
	best, bestN := -1, 0
	for i := 0; i < len(sh.Rows) && i < 10; i++ {
		n := 0
		for _, c := range sh.Rows[i] {
			if strings.TrimSpace(c) != "" {
				n++
			}
		}
		if n > bestN {
			best, bestN = i, n
		}
	}
	if best < 0 {
		return
	}
	a.Headers = sh.Rows[best]
	a.Rows = 0
	for _, r := range sh.Rows[best+1:] {
		if !blankRow(r) {
			a.Rows++
		}
	}
}
