package expenses

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Recurring expense templates: a template is an expense request body plus a
// day of the month. The daily "recurring_expenses" River job creates the
// expense for every active template whose next_run has come, dated next_run,
// then moves next_run to the same day next month (clamped to the month's
// last day).

func init() {
	app.OnWorker(func(d *app.Deps) {
		jobs.Register(&RecurringWorker{D: d})
		jobs.RegisterPeriodic(6*time.Hour, func() river.JobArgs { return RecurringArgs{} })
	})
}

// RecurringArgs runs the recurring expense sweep.
type RecurringArgs struct{}

func (RecurringArgs) Kind() string { return "recurring_expenses" }

// RecurringWorker creates due recurring expenses.
type RecurringWorker struct {
	river.WorkerDefaults[RecurringArgs]
	D *app.Deps
}

func (w *RecurringWorker) Work(ctx context.Context, _ *river.Job[RecurringArgs]) error {
	_, err := RunRecurring(ctx, w.D, wibToday(time.Now()))
	return err
}

func wibToday(now time.Time) time.Time {
	t := now.In(time.FixedZone("WIB", 7*3600))
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// RunOn returns the date in month m (any day of it) for dayOfMonth, clamped to
// the month's last day.
func RunOn(m time.Time, dayOfMonth int) time.Time {
	first := time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	if dayOfMonth > last {
		dayOfMonth = last
	}
	return first.AddDate(0, 0, dayOfMonth-1)
}

// FirstRun is the first run date on or after start.
func FirstRun(start time.Time, dayOfMonth int) time.Time {
	d := RunOn(start, dayOfMonth)
	if d.Before(start) {
		d = RunOn(start.AddDate(0, 0, 32-start.Day()), dayOfMonth)
	}
	return d
}

// NextRun is the run after prev.
func NextRun(prev time.Time, dayOfMonth int) time.Time {
	first := time.Date(prev.Year(), prev.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	return RunOn(first, dayOfMonth)
}

// RunRecurring creates the expenses due on or before today for every
// business and returns how many were created. Each template runs in its own
// transaction; a failure is stored in last_error and the template moves on.
func RunRecurring(ctx context.Context, d *app.Deps, today time.Time) (int, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id FROM expense_recurring WHERE active AND next_run <= $1 ORDER BY next_run`, today)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	created := 0
	for _, id := range ids {
		for i := 0; i < 24; i++ { // catch up at most two years of missed runs
			done, more, err := runOne(ctx, d, id, today)
			if err != nil {
				return created, err
			}
			if done {
				created++
			}
			if !more {
				break
			}
		}
	}
	return created, nil
}

// runOne creates one expense for template id if it is still due. more
// reports whether the template is still due afterwards.
func runOne(ctx context.Context, d *app.Deps, id uuid.UUID, today time.Time) (created, more bool, err error) {
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		var t sqlc.ExpenseRecurring
		err := tx.QueryRow(ctx, `SELECT id, business_id, name, template, day_of_month, next_run, end_date, active, last_run_at, last_error, created_at, updated_at
			FROM expense_recurring WHERE id = $1 FOR UPDATE SKIP LOCKED`, id).Scan(&t.ID, &t.BusinessID, &t.Name, &t.Template, &t.DayOfMonth,
			&t.NextRun, &t.EndDate, &t.Active, &t.LastRunAt, &t.LastError, &t.CreatedAt, &t.UpdatedAt)
		if err != nil {
			if dbx.IsNoRows(err) {
				return nil
			}
			return err
		}
		if !t.Active || t.NextRun.After(today) {
			return nil
		}
		var b tenancy.Business
		b.ID = t.BusinessID
		if err := tx.QueryRow(ctx, `SELECT name, plan, plan_until, lock_date, locale FROM businesses WHERE id = $1`, t.BusinessID).
			Scan(&b.Name, &b.Plan, &b.PlanUntil, &b.LockDate, &b.Locale); err != nil {
			return err
		}
		bctx := audit.AsSystem(tenancy.With(ctx, b))
		runDate := t.NextRun
		lastErr := ""
		if _, err := tx.Exec(ctx, "SAVEPOINT recurring"); err != nil {
			return err
		}
		if _, err := createFromTemplate(bctx, tx, t, runDate); err != nil {
			var he *httpjson.Error
			if !asHTTP(err, &he) {
				return err
			}
			if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT recurring"); err != nil {
				return err
			}
			lastErr = he.Code + ": " + he.Message
		} else {
			created = true
		}
		next := NextRun(runDate, int(t.DayOfMonth))
		active := t.EndDate == nil || !next.After(*t.EndDate)
		more = active && !next.After(today)
		return sqlc.New(tx).AdvanceExpenseRecurring(ctx, sqlc.AdvanceExpenseRecurringParams{ID: t.ID, NextRun: next, Active: active, LastError: lastErr})
	})
	return created, more, err
}

func asHTTP(err error, target **httpjson.Error) bool {
	return errors.As(err, target)
}

func createFromTemplate(ctx context.Context, q dbx.Querier, t sqlc.ExpenseRecurring, date time.Time) (View, error) {
	var in Input
	if err := json.Unmarshal(t.Template, &in); err != nil {
		return View{}, httpjson.Invalid(map[string]string{"template": "invalid"})
	}
	in.Date = datex.Of(date)
	in.DueDate = datex.Date{}
	in.AttachmentIDs = nil
	in.Slips = nil
	in.RecurringID = &t.ID
	if in.Memo == "" {
		in.Memo = t.Name
	}
	return Save(ctx, q, nil, in)
}

type recurringReq struct {
	Name       string     `json:"name"`
	Template   Input      `json:"template"`
	DayOfMonth int        `json:"day_of_month"`
	StartDate  datex.Date `json:"start_date"` // first run on or after this date; default today
	NextRun    datex.Date `json:"next_run"`   // set explicitly to override
	EndDate    datex.Date `json:"end_date"`
	Active     *bool      `json:"active"`
}

func (req *recurringReq) params() (name string, tmpl []byte, next time.Time, end *time.Time, active bool, err error) {
	f := map[string]string{}
	name = strings.TrimSpace(req.Name)
	if name == "" {
		f["name"] = "required"
	}
	if req.DayOfMonth < 1 || req.DayOfMonth > 31 {
		f["day_of_month"] = "invalid"
	}
	if len(req.Template.Lines) == 0 {
		f["template.lines"] = "required"
	}
	if !req.Template.PayLater && req.Template.PayFromAccountID == nil {
		f["template.pay_from_account_id"] = "required"
	}
	if len(f) > 0 {
		return "", nil, next, nil, false, httpjson.Invalid(f)
	}
	req.Template.Date = datex.Date{}
	tmpl, _ = json.Marshal(req.Template)
	start := req.StartDate.Time
	if start.IsZero() {
		start = wibToday(time.Now())
	}
	next = FirstRun(start, req.DayOfMonth)
	if !req.NextRun.IsZero() {
		next = req.NextRun.Time
	}
	active = req.Active == nil || *req.Active
	return name, tmpl, next, req.EndDate.Ptr(), active, nil
}

// RecurringView shows the template decoded.
type RecurringView struct {
	sqlc.ExpenseRecurring
	Template json.RawMessage `json:"template"`
}

func recurringView(t sqlc.ExpenseRecurring) RecurringView {
	return RecurringView{ExpenseRecurring: t, Template: json.RawMessage(t.Template)}
}

func (h *handlers) listRecurring(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListExpenseRecurring(r.Context(), tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	out := make([]RecurringView, 0, len(rows))
	for _, t := range rows {
		out = append(out, recurringView(t))
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) createRecurring(w http.ResponseWriter, r *http.Request) error {
	var req recurringReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	name, tmpl, next, end, active, err := req.params()
	if err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	var t sqlc.ExpenseRecurring
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		t, err = sqlc.New(tx).InsertExpenseRecurring(r.Context(), sqlc.InsertExpenseRecurringParams{BusinessID: b.ID, Name: name,
			Template: tmpl, DayOfMonth: int32(req.DayOfMonth), NextRun: next, EndDate: end, Active: active})
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "create", Entity: "recurring_expense", EntityID: t.ID, Summary: name})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, recurringView(t))
	return nil
}

func (h *handlers) updateRecurring(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req recurringReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	name, tmpl, next, end, active, err := req.params()
	if err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	var t sqlc.ExpenseRecurring
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		t, err = sqlc.New(tx).UpdateExpenseRecurring(r.Context(), sqlc.UpdateExpenseRecurringParams{BusinessID: b.ID, ID: id, Name: name,
			Template: tmpl, DayOfMonth: int32(req.DayOfMonth), NextRun: next, EndDate: end, Active: active})
		if err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "recurring_expense", EntityID: t.ID, Summary: name})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, recurringView(t))
	return nil
}

func (h *handlers) deleteRecurring(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).DeleteExpenseRecurring(r.Context(), sqlc.DeleteExpenseRecurringParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "delete", Entity: "recurring_expense", EntityID: id})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// runRecurring creates an expense from a template now (dated today or the
// body's date) without moving next_run.
func (h *handlers) runRecurring(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		Date datex.Date `json:"date"`
	}
	_ = httpjson.Decode(r, &req)
	date := req.Date.Time
	if date.IsZero() {
		date = wibToday(time.Now())
	}
	b := tenancy.From(r.Context())
	var v View
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		t, err := sqlc.New(tx).GetExpenseRecurring(r.Context(), sqlc.GetExpenseRecurringParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return httpjson.ErrNotFound
		}
		v, err = createFromTemplate(r.Context(), tx, t, date)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, v)
	return nil
}
