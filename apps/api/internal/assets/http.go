package assets

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

type handlers struct{ d *app.Deps }

// Mount adds /asset-categories, /fixed-asset-groups and /assets.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModAssets, tenancy.View)
	create := tenancy.Require(tenancy.ModAssets, tenancy.Create)
	edit := tenancy.Require(tenancy.ModAssets, tenancy.Edit)
	del := tenancy.Require(tenancy.ModAssets, tenancy.Delete)

	r.With(view).Method("GET", "/fiscal-asset-groups", httpjson.Handler(h.fiscalGroups))
	r.With(view).Method("GET", "/asset-categories", httpjson.Handler(h.listCategories))
	r.With(create).Method("POST", "/asset-categories", httpjson.Handler(h.createCategory))
	r.With(edit).Method("PATCH", "/asset-categories/{id}", httpjson.Handler(h.updateCategory))
	r.With(del).Method("DELETE", "/asset-categories/{id}", httpjson.Handler(h.deleteCategory))

	r.With(view).Method("GET", "/assets", httpjson.Handler(h.list))
	r.With(create).Method("POST", "/assets", httpjson.Handler(h.create))
	r.With(view).Method("GET", "/assets/depreciation/due", httpjson.Handler(h.due))
	r.With(edit).Method("POST", "/assets/depreciation/run", httpjson.Handler(h.run))
	r.With(view).Method("GET", "/assets/reports/register", httpjson.Handler(h.register))
	r.With(view).Method("GET", "/assets/reports/fiscal", httpjson.Handler(h.fiscal))
	r.With(view).Method("GET", "/assets/{id}", httpjson.Handler(h.get))
	r.With(edit).Method("PATCH", "/assets/{id}", httpjson.Handler(h.update))
	r.With(del).Method("DELETE", "/assets/{id}", httpjson.Handler(h.delete))
	r.With(view).Method("GET", "/assets/{id}/schedule", httpjson.Handler(h.schedule))
	r.With(edit).Method("POST", "/assets/{id}/dispose", httpjson.Handler(h.dispose))
	r.With(edit).Method("POST", "/assets/{id}/undo-disposal", httpjson.Handler(h.undoDisposal))
	r.With(edit).Method("POST", "/assets/{id}/reset-depreciation", httpjson.Handler(h.resetDepreciation))
}

func (h *handlers) fiscalGroups(w http.ResponseWriter, r *http.Request) error {
	httpjson.OK(w, FiscalGroups)
	return nil
}

// --- categories ---

type categoryReq struct {
	Name                 string     `json:"name"`
	AssetAccountID       *uuid.UUID `json:"asset_account_id"`
	AccumulatedAccountID *uuid.UUID `json:"accumulated_account_id"`
	ExpenseAccountID     *uuid.UUID `json:"expense_account_id"`
	Method               string     `json:"method"`
	UsefulLifeMonths     int32      `json:"useful_life_months"`
	FiscalGroup          string     `json:"fiscal_group"`
	FiscalMethod         string     `json:"fiscal_method"`
	IsArchived           bool       `json:"is_archived"`
}

func (c *categoryReq) validate(r *http.Request, q dbx.Querier) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Method == "" {
		c.Method = StraightLine
	}
	if c.FiscalMethod == "" {
		c.FiscalMethod = StraightLine
	}
	f := map[string]string{}
	if c.Name == "" {
		f["name"] = "required"
	}
	switch c.Method {
	case StraightLine, DecliningBalance:
		if c.UsefulLifeMonths <= 0 {
			f["useful_life_months"] = "required"
		}
	case NoDepreciation:
	default:
		f["method"] = "invalid_method"
	}
	g, ok := Fiscal(c.FiscalGroup)
	if !ok {
		f["fiscal_group"] = "invalid_fiscal_group"
	}
	switch c.FiscalMethod {
	case StraightLine:
	case DecliningBalance:
		if ok && (g.Building || !g.Depreciable) {
			f["fiscal_method"] = "straight_line_only"
		}
	default:
		f["fiscal_method"] = "invalid_method"
	}
	b := tenancy.From(r.Context())
	qs := sqlc.New(q)
	for field, id := range map[string]*uuid.UUID{"asset_account_id": c.AssetAccountID, "accumulated_account_id": c.AccumulatedAccountID, "expense_account_id": c.ExpenseAccountID} {
		if id == nil {
			continue
		}
		a, err := qs.GetAccount(r.Context(), sqlc.GetAccountParams{BusinessID: b.ID, ID: *id})
		if err != nil {
			f[field] = "not_found"
		} else if a.IsHeader || a.IsArchived {
			f[field] = "header_or_archived"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

func (h *handlers) listCategories(w http.ResponseWriter, r *http.Request) error {
	b := tenancy.From(r.Context())
	rows, err := sqlc.New(h.d.Pool).ListAssetCategories(r.Context(), b.ID)
	if err != nil {
		return err
	}
	out, err := categoryViews(r.Context(), h.d.Pool, b.ID, rows)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) createCategory(w http.ResponseWriter, r *http.Request) error {
	var req categoryReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	var c sqlc.AssetCategory
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		if err := req.validate(r, tx); err != nil {
			return err
		}
		c, err = sqlc.New(tx).InsertAssetCategory(r.Context(), sqlc.InsertAssetCategoryParams{
			BusinessID: b.ID, Name: req.Name, AssetAccountID: req.AssetAccountID, AccumulatedAccountID: req.AccumulatedAccountID,
			ExpenseAccountID: req.ExpenseAccountID, Method: req.Method, UsefulLifeMonths: req.UsefulLifeMonths,
			FiscalGroup: req.FiscalGroup, FiscalMethod: req.FiscalMethod,
		})
		if err != nil {
			if dbx.IsUniqueViolation(err) {
				return httpjson.Conflict("name_taken", "an asset category with this name already exists")
			}
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "create", Entity: "asset_category", EntityID: c.ID, Summary: c.Name})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, c)
	return nil
}

func (h *handlers) updateCategory(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req categoryReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	var c sqlc.AssetCategory
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		if err := req.validate(r, tx); err != nil {
			return err
		}
		c, err = sqlc.New(tx).UpdateAssetCategory(r.Context(), sqlc.UpdateAssetCategoryParams{
			BusinessID: b.ID, ID: id, Name: req.Name, AssetAccountID: req.AssetAccountID, AccumulatedAccountID: req.AccumulatedAccountID,
			ExpenseAccountID: req.ExpenseAccountID, Method: req.Method, UsefulLifeMonths: req.UsefulLifeMonths,
			FiscalGroup: req.FiscalGroup, FiscalMethod: req.FiscalMethod, IsArchived: req.IsArchived,
		})
		if err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			if dbx.IsUniqueViolation(err) {
				return httpjson.Conflict("name_taken", "an asset category with this name already exists")
			}
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "asset_category", EntityID: c.ID, Summary: c.Name})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, c)
	return nil
}

func (h *handlers) deleteCategory(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	b := tenancy.From(r.Context())
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		used, err := q.AssetCategoryInUse(r.Context(), sqlc.AssetCategoryInUseParams{BusinessID: b.ID, CategoryID: &id})
		if err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("category_in_use", "assets use this category; archive it instead")
		}
		n, err := q.DeleteAssetCategory(r.Context(), sqlc.DeleteAssetCategoryParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "delete", Entity: "asset_category", EntityID: id})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

// --- assets ---

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	b := tenancy.From(r.Context())
	p := sqlc.ListFixedAssetsParams{BusinessID: b.ID}
	if v, err := uuid.Parse(r.URL.Query().Get("category_id")); err == nil {
		p.CategoryID = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListFixedAssets(r.Context(), p)
	if err != nil {
		return err
	}
	sums, err := postedSums(r.Context(), h.d.Pool, b.ID, time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	out := make([]AssetView, 0, len(rows))
	for _, a := range rows {
		out = append(out, view(a, sums[a.ID]))
	}
	return h.listResponse(w, r, out)
}

func (h *handlers) load(r *http.Request) (sqlc.FixedAsset, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return sqlc.FixedAsset{}, httpjson.ErrNotFound
	}
	a, err := sqlc.New(h.d.Pool).GetFixedAsset(r.Context(), sqlc.GetFixedAssetParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return a, httpjson.ErrNotFound
		}
		return a, err
	}
	return a, nil
}

func (h *handlers) respond(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) error {
	a, err := sqlc.New(h.d.Pool).GetFixedAsset(r.Context(), sqlc.GetFixedAssetParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		return err
	}
	sums, err := postedSums(r.Context(), h.d.Pool, a.BusinessID, time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	httpjson.Write(w, status, view(a, sums[a.ID]))
	return nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	a, err := h.load(r)
	if err != nil {
		return err
	}
	sums, err := postedSums(r.Context(), h.d.Pool, a.BusinessID, time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	d, err := detail(r.Context(), h.d.Pool, view(a, sums[a.ID]))
	if err != nil {
		return err
	}
	httpjson.OK(w, d)
	return nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	var req AssetInput
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	var a sqlc.FixedAsset
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		a, err = CreateAsset(r.Context(), tx, req)
		return err
	})
	if err != nil {
		return err
	}
	return h.respond(w, r, http.StatusCreated, a.ID)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req AssetInput
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		_, err := UpdateAsset(r.Context(), tx, id, req)
		return err
	})
	if err != nil {
		return err
	}
	return h.respond(w, r, http.StatusOK, id)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return DeleteAsset(r.Context(), tx, id) }); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *handlers) schedule(w http.ResponseWriter, r *http.Request) error {
	a, err := h.load(r)
	if err != nil {
		return err
	}
	s, err := AssetSchedule(r.Context(), h.d.Pool, a)
	if err != nil {
		return err
	}
	httpjson.OK(w, s)
	return nil
}

func (h *handlers) dispose(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req DisposalInput
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		_, err := Dispose(r.Context(), tx, id, req)
		return err
	})
	if err != nil {
		return err
	}
	return h.respond(w, r, http.StatusOK, id)
}

func (h *handlers) undoDisposal(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		_, err := UndoDisposal(r.Context(), tx, id)
		return err
	})
	if err != nil {
		return err
	}
	return h.respond(w, r, http.StatusOK, id)
}

func (h *handlers) resetDepreciation(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req struct {
		After datex.Date `json:"after"` // reverse months posted after this date; empty = all
	}
	if r.ContentLength != 0 {
		if err := httpjson.Decode(r, &req); err != nil {
			return err
		}
	}
	var n int
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		n, err = ResetDepreciation(r.Context(), tx, id, req.After.Time)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]int{"reversed": n})
	return nil
}

func throughParam(s string) (Month, error) {
	if s == "" {
		return MonthOf(time.Now()), nil
	}
	m, err := ParseMonth(s)
	if err != nil {
		return m, httpjson.Invalid(map[string]string{"through": "invalid_month"})
	}
	return m, nil
}

func (h *handlers) run(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Through string `json:"through"` // YYYY-MM
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if req.Through == "" {
		return httpjson.Invalid(map[string]string{"through": "required"})
	}
	through, err := throughParam(req.Through)
	if err != nil {
		return err
	}
	var res RunResult
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		res, err = RunDepreciation(r.Context(), tx, through)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, res)
	return nil
}

func (h *handlers) due(w http.ResponseWriter, r *http.Request) error {
	through, err := throughParam(r.URL.Query().Get("through"))
	if err != nil {
		return err
	}
	rows, err := Due(r.Context(), h.d.Pool, through)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"through": through, "assets": rows})
	return nil
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) error {
	asOf := datex.Of(time.Now()).Time
	if v := r.URL.Query().Get("as_of"); v != "" {
		d, err := datex.Parse(v)
		if err != nil {
			return httpjson.Invalid(map[string]string{"as_of": "invalid_date"})
		}
		asOf = d.Time
	}
	rep, err := Register(r.Context(), h.d.Pool, asOf)
	if err != nil {
		return err
	}
	if file, err := wantsFile(r); err != nil {
		return err
	} else if file {
		return export.Respond(w, r, registerReport(r, rep))
	}
	httpjson.OK(w, rep)
	return nil
}

func (h *handlers) fiscal(w http.ResponseWriter, r *http.Request) error {
	year := time.Now().Year()
	if v := r.URL.Query().Get("year"); v != "" {
		y, err := strconv.Atoi(v)
		if err != nil || y < 1900 || y > 3000 {
			return httpjson.Invalid(map[string]string{"year": "invalid_year"})
		}
		year = y
	}
	rep, err := FiscalCorrection(r.Context(), h.d.Pool, year)
	if err != nil {
		return err
	}
	if file, err := wantsFile(r); err != nil {
		return err
	} else if file {
		return export.Respond(w, r, fiscalReport(r, rep))
	}
	httpjson.OK(w, rep)
	return nil
}
