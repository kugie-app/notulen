package reimbursements

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/budgets"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "reimbursements", Mount: Mount})
	app.RegisterActionSource("reimbursements_payable", payableSource)
}

// The tables are not synced to the browser: the sync proxy filters by
// business only, and members must not receive each other's requests.

type handlers struct{ d *app.Deps }

// Mount adds /reimbursements, /reimbursement-payments and /expense-categories.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModReimbursements, tenancy.View)
	create := tenancy.Require(tenancy.ModReimbursements, tenancy.Create)
	edit := tenancy.Require(tenancy.ModReimbursements, tenancy.Edit)

	r.With(view).Method("GET", "/reimbursements", httpjson.Handler(h.list))
	r.With(create).Method("POST", "/reimbursements", httpjson.Handler(h.save))
	r.With(view).Method("GET", "/reimbursements/counts", httpjson.Handler(h.counts))
	r.With(view).Method("GET", "/reimbursements/options", httpjson.Handler(h.options))
	r.With(view).Method("GET", "/reimbursements/route", httpjson.Handler(h.route))
	r.With(view).Method("POST", "/reimbursements/preview", httpjson.Handler(h.preview))
	r.With(edit).Method("PUT", "/reimbursements/payout", httpjson.Handler(h.setPayout))
	r.With(view).Method("GET", "/reimbursements/{id}", httpjson.Handler(h.get))
	r.With(edit).Method("PUT", "/reimbursements/{id}", httpjson.Handler(h.save))
	r.With(edit).Method("DELETE", "/reimbursements/{id}", httpjson.Handler(h.delete))
	r.With(edit).Method("POST", "/reimbursements/{id}/submit", h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ decision) error { return Submit(ctx, d, tx, id) }))
	r.With(edit).Method("POST", "/reimbursements/{id}/withdraw", h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ decision) error { return Withdraw(ctx, tx, id) }))
	// Who may decide or undo comes from the approval steps, not the module.
	for path, dec := range map[string]string{"approve": "approved", "return": "returned", "reject": "rejected"} {
		r.With(view).Method("POST", "/reimbursements/{id}/"+path, h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, in decision) error {
			return Decide(ctx, d, tx, id, in.StepID, dec, in.Note)
		}))
	}
	r.With(view).Method("POST", "/reimbursements/{id}/undo", h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ decision) error { return Undo(ctx, tx, id) }))

	r.With(tenancy.Require(tenancy.ModExpenses, tenancy.Edit)).Method("PUT", "/reimbursements/{id}/accounts", httpjson.Handler(h.setAccounts))
	r.With(tenancy.Require(tenancy.ModExpenses, tenancy.Create)).Method("POST", "/reimbursement-payments", httpjson.Handler(h.pay))
	r.With(tenancy.Require(tenancy.ModExpenses, tenancy.Delete)).Method("POST", "/reimbursement-payments/{id}/void", httpjson.Handler(h.voidPayment))

	r.With(tenancy.Require(tenancy.ModSettings, tenancy.View)).Method("GET", "/expense-categories", httpjson.Handler(h.categories))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("POST", "/expense-categories", httpjson.Handler(h.saveCategory))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("PUT", "/expense-categories/{id}", httpjson.Handler(h.saveCategory))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("DELETE", "/expense-categories/{id}", httpjson.Handler(h.archiveCategory))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

func (h *handlers) tx(r *http.Request, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return fn(r.Context(), tx) })
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	v := r.URL.Query()
	f := ListFilter{Scope: v.Get("scope"), Status: v.Get("status"), Query: v.Get("q")}
	f.Limit, _ = strconv.Atoi(v.Get("limit"))
	f.Offset, _ = strconv.Atoi(v.Get("offset"))
	rows, err := List(r.Context(), h.d.Pool, f)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) counts(w http.ResponseWriter, r *http.Request) error {
	c, err := Count(r.Context(), h.d.Pool)
	if err != nil {
		return err
	}
	httpjson.OK(w, c)
	return nil
}

// options is what the form needs.
func (h *handlers) options(w http.ResponseWriter, r *http.Request) error {
	var out struct {
		Categories          []Category                   `json:"categories"`
		Departments         []approvals.DepartmentOption `json:"departments"`
		DepartmentID        *uuid.UUID                   `json:"department_id"`
		ReceiptRequiredOver money.D                      `json:"receipt_required_over"`
		Payout              Payout                       `json:"payout"`
	}
	err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error {
		b := tenancy.From(ctx)
		if err := EnsureSetup(ctx, tx, b.ID); err != nil {
			return err
		}
		var err error
		if out.Categories, err = Categories(ctx, tx, b.Can(tenancy.ModExpenses, tenancy.View)); err != nil {
			return err
		}
		if out.Departments, out.DepartmentID, err = approvals.DepartmentOptions(ctx, tx); err != nil {
			return err
		}
		s, err := approvals.LoadSettings(ctx, tx)
		if err != nil {
			return err
		}
		out.ReceiptRequiredOver = s.ReceiptRequiredOver
		out.Payout, err = getPayout(ctx, tx, b.UserID)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

// route previews who would approve: ?department_id=&total=.
func (h *handlers) route(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	req := approvals.Request{Entity: Source, SubmittedBy: tenancy.From(ctx).UserID}
	if id, err := uuid.Parse(r.URL.Query().Get("department_id")); err == nil {
		req.DepartmentID = &id
	}
	total, err := money.Parse(r.URL.Query().Get("total"))
	if err != nil {
		return httpjson.Invalid(map[string]string{"total": "invalid"})
	}
	req.Total = total
	s, err := approvals.LoadSettings(ctx, h.d.Pool)
	if err != nil {
		return err
	}
	req.Tiers = s.ReimbursementTiers
	steps, err := approvals.Plan(ctx, h.d.Pool, req)
	if err != nil {
		return err
	}
	httpjson.OK(w, steps)
	return nil
}

// preview says who would approve the request being typed, and whether it goes
// over a budget.
func (h *handlers) preview(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DepartmentID *uuid.UUID `json:"department_id"`
		Lines        []struct {
			CategoryID *uuid.UUID `json:"category_id"`
			Amount     money.D    `json:"amount"`
		} `json:"lines"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	parts, total := make([]budgets.Part, len(in.Lines)), money.Zero
	for i, l := range in.Lines {
		parts[i] = budgets.Part{CategoryID: l.CategoryID, Amount: l.Amount}
		total = total.Add(l.Amount)
	}
	impact, err := budgets.Check(ctx, h.d.Pool, in.DepartmentID, Now(), parts, false)
	if err != nil {
		return err
	}
	s, err := approvals.LoadSettings(ctx, h.d.Pool)
	if err != nil {
		return err
	}
	steps, err := approvals.Plan(ctx, h.d.Pool, approvals.Request{DepartmentID: in.DepartmentID, SubmittedBy: tenancy.From(ctx).UserID, Total: total,
		Tiers: s.ReimbursementTiers, NeedOwner: s.OverBudgetOwner && budgets.Over(impact)})
	if err != nil {
		return err
	}
	if impact, err = budgets.Hide(ctx, h.d.Pool, in.DepartmentID, impact, false); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"steps": steps, "budget": impact})
	return nil
}

func (h *handlers) setPayout(w http.ResponseWriter, r *http.Request) error {
	var in Payout
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return SetPayout(ctx, tx, in) }); err != nil {
		return err
	}
	out, err := getPayout(r.Context(), h.d.Pool, tenancy.From(r.Context()).UserID)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) respond(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) error {
	v, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.Write(w, status, v)
	return nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.respond(w, r, id, http.StatusOK)
}

func (h *handlers) save(w http.ResponseWriter, r *http.Request) error {
	var in Input
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var id *uuid.UUID
	status := http.StatusCreated
	if chi.URLParam(r, "id") != "" {
		v, err := idParam(r)
		if err != nil {
			return err
		}
		id, status = &v, http.StatusOK
	}
	var saved uuid.UUID
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) (err error) {
		saved, err = Save(ctx, h.d, tx, id, in)
		return err
	}); err != nil {
		return err
	}
	return h.respond(w, r, saved, status)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return Delete(ctx, tx, id) }); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"id": id, "deleted": true})
	return nil
}

type decision struct {
	StepID uuid.UUID `json:"step_id"`
	Note   string    `json:"note"`
}

func (h *handlers) change(fn func(ctx context.Context, tx pgx.Tx, id uuid.UUID, in decision) error) http.Handler {
	return httpjson.Handler(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		var in decision
		if r.ContentLength != 0 {
			if err := httpjson.Decode(r, &in); err != nil {
				return err
			}
		}
		if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, tx, id, in) }); err != nil {
			return err
		}
		return h.respond(w, r, id, http.StatusOK)
	})
}

func (h *handlers) setAccounts(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in struct {
		Lines []AccountChange `json:"lines"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return SetAccounts(ctx, tx, id, in.Lines) }); err != nil {
		return err
	}
	return h.respond(w, r, id, http.StatusOK)
}

func (h *handlers) pay(w http.ResponseWriter, r *http.Request) error {
	var in PayInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var ids []uuid.UUID
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) (err error) {
		ids, err = Pay(ctx, h.d, tx, in)
		return err
	}); err != nil {
		return err
	}
	httpjson.Created(w, map[string]any{"payment_ids": ids})
	return nil
}

func (h *handlers) voidPayment(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return VoidPayment(ctx, tx, id) }); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"id": id, "voided": true})
	return nil
}

func (h *handlers) categories(w http.ResponseWriter, r *http.Request) error {
	var out []Category
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) (err error) {
		if err = EnsureSetup(ctx, tx, tenancy.From(ctx).ID); err == nil {
			out, err = Categories(ctx, tx, true)
		}
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) saveCategory(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name      string    `json:"name"`
		AccountID uuid.UUID `json:"account_id"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var id *uuid.UUID
	if chi.URLParam(r, "id") != "" {
		v, err := idParam(r)
		if err != nil {
			return err
		}
		id = &v
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return SaveCategory(ctx, tx, id, in.Name, in.AccountID) }); err != nil {
		return err
	}
	return h.categories(w, r)
}

func (h *handlers) archiveCategory(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error { return ArchiveCategory(ctx, tx, id) }); err != nil {
		return err
	}
	return h.categories(w, r)
}

// payableSource reminds finance of approved requests. Approvals waiting for
// one person are not an action: snoozing is shared by the whole business.
func payableSource(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	var n int
	var total money.D
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(total), 0) FROM reimbursements WHERE business_id = $1 AND status = 'approved'`, tenancy.From(ctx).ID).Scan(&n, &total); err != nil || n == 0 {
		return nil, err
	}
	en := "reimbursements"
	if n == 1 {
		en = "reimbursement"
	}
	return []app.Action{{Key: "reimbursements_payable", Kind: "reimbursements_payable", Tone: "warning", Priority: 30, Count: n, Amount: &total,
		Title: fmt.Sprintf("%d reimburse siap dibayar", n), Detail: "Total Rp " + export.FormatAmount(total, 0, "id"), Label: "Bayar",
		TitleEn: fmt.Sprintf("%d %s to pay", n, en), DetailEn: "Total Rp " + export.FormatAmount(total, 0, "en"), LabelEn: "Pay",
		Entity: Source, Path: "/reimbursements?tab=approved", Module: tenancy.ModExpenses}}, nil
}
