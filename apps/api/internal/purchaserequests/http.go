package purchaserequests

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/budgets"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/reimbursements"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() { app.Register(app.Module{Name: "purchase_requests", Mount: Mount}) }

type handlers struct{ d *app.Deps }

// Mount adds /purchase-requests. The module is the one for a member's own
// requests; it covers reimbursements and purchase requests alike.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModReimbursements, tenancy.View)
	create := tenancy.Require(tenancy.ModReimbursements, tenancy.Create)
	edit := tenancy.Require(tenancy.ModReimbursements, tenancy.Edit)

	r.With(view).Method("GET", "/purchase-requests", httpjson.Handler(h.list))
	r.With(create).Method("POST", "/purchase-requests", httpjson.Handler(h.save))
	r.With(view).Method("GET", "/purchase-requests/options", httpjson.Handler(h.options))
	r.With(view).Method("POST", "/purchase-requests/preview", httpjson.Handler(h.preview))
	r.With(view).Method("GET", "/purchase-requests/{id}", httpjson.Handler(h.get))
	r.With(edit).Method("PUT", "/purchase-requests/{id}", httpjson.Handler(h.save))
	r.With(edit).Method("DELETE", "/purchase-requests/{id}", httpjson.Handler(h.delete))
	r.With(edit).Method("POST", "/purchase-requests/{id}/withdraw", h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ decision) error { return Withdraw(ctx, tx, id) }))
	// Who may decide or undo comes from the approval steps, not the module.
	for path, dec := range map[string]string{"approve": "approved", "return": "returned", "reject": "rejected"} {
		r.With(view).Method("POST", "/purchase-requests/{id}/"+path, h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, in decision) error {
			return Decide(ctx, d, tx, id, in.StepID, dec, in.Note)
		}))
	}
	r.With(view).Method("POST", "/purchase-requests/{id}/undo", h.change(func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ decision) error { return Undo(ctx, tx, id) }))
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

// SupplierOption is a supplier to pick. Employees get the name and how it
// charges PPN, nothing else.
type SupplierOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	PPN  string    `json:"ppn"`
}

// Named is something with a name to pick.
type Named struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// options is what the form needs.
func (h *handlers) options(w http.ResponseWriter, r *http.Request) error {
	var out struct {
		Categories   []reimbursements.Category    `json:"categories"`
		Departments  []approvals.DepartmentOption `json:"departments"`
		DepartmentID *uuid.UUID                   `json:"department_id"`
		Suppliers    []SupplierOption             `json:"suppliers"`
		Units        []Named                      `json:"units"`
	}
	if err := h.tx(r, func(ctx context.Context, tx pgx.Tx) error {
		b := tenancy.From(ctx)
		err := Setup(ctx, tx)
		if err != nil {
			return err
		}
		if out.Categories, err = reimbursements.Categories(ctx, tx, b.Can(tenancy.ModPurchases, tenancy.View)); err != nil {
			return err
		}
		if out.Departments, out.DepartmentID, err = approvals.DepartmentOptions(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, name, CASE WHEN NOT is_pkp THEN 'none' WHEN prices_include_tax THEN 'included' ELSE 'excluded' END
			FROM contacts WHERE business_id = $1 AND is_supplier AND NOT is_archived ORDER BY lower(name), id`, b.ID)
		if err != nil {
			return err
		}
		if out.Suppliers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SupplierOption]); err != nil {
			return err
		}
		if rows, err = tx.Query(ctx, `SELECT id, name FROM units WHERE business_id = $1 AND NOT is_archived ORDER BY lower(name)`, b.ID); err != nil {
			return err
		}
		out.Units, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Named])
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

// preview works out the totals of the request being typed, who would approve
// it and whether it goes over a budget.
func (h *handlers) preview(w http.ResponseWriter, r *http.Request) error {
	var in Input
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	if err := in.clean(); err != nil {
		return err
	}
	p, err := price(ctx, h.d.Pool, in)
	if err != nil {
		return err
	}
	parts := make([]budgets.Part, len(in.Lines))
	for i, l := range in.Lines {
		parts[i] = budgets.Part{CategoryID: l.CategoryID, Amount: p.Lines[i].Cost}
	}
	impact, err := budgets.Check(ctx, h.d.Pool, in.DepartmentID, Now(), parts, false)
	if err != nil {
		return err
	}
	s, err := approvals.LoadSettings(ctx, h.d.Pool)
	if err != nil {
		return err
	}
	needOwner := s.OverBudgetOwner && budgets.Over(impact)
	steps, err := approvals.Plan(ctx, h.d.Pool, approvals.Request{DepartmentID: in.DepartmentID, SubmittedBy: tenancy.From(ctx).UserID, Total: p.Total,
		Tiers: s.PurchaseTiers, NeedOwner: needOwner})
	if err != nil {
		return err
	}
	if impact, err = budgets.Hide(ctx, h.d.Pool, in.DepartmentID, impact, false); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"subtotal": p.Subtotal, "dpp": p.DPP, "ppn_total": p.Order.PPN, "total": p.Total, "other_base": p.Code == "04",
		"steps": steps, "budget": impact, "above": approvals.Above(s.PurchaseTiers, p.Total), "over_budget_owner": needOwner})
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
