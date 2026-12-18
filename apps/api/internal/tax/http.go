package tax

import (
	"context"
	"errors"
	"net/http"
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
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.OnBusinessCreated("taxes", Seed)
	app.Register(app.Module{Name: "tax", Mount: Mount})
	app.SyncTable("taxes", "tax_groups")
	shapes.TableModule["taxes"] = tenancy.ModTax
	shapes.TableModule["tax_groups"] = tenancy.ModTax
}

type handlers struct{ d *app.Deps }

// Mount adds /taxes, /tax-groups and /tax/*.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModTax, tenancy.View)
	create := tenancy.Require(tenancy.ModTax, tenancy.Create)
	edit := tenancy.Require(tenancy.ModTax, tenancy.Edit)
	del := tenancy.Require(tenancy.ModTax, tenancy.Delete)
	r.With(view).Method("GET", "/taxes", httpjson.Handler(h.listTaxes))
	r.With(create).Method("POST", "/taxes", httpjson.Handler(h.createTax))
	r.With(view).Method("GET", "/taxes/{id}", httpjson.Handler(h.getTax))
	r.With(edit).Method("PUT", "/taxes/{id}", httpjson.Handler(h.updateTax))
	r.With(del).Method("DELETE", "/taxes/{id}", httpjson.Handler(h.deleteTax))

	r.With(view).Method("GET", "/tax-groups", httpjson.Handler(h.listGroups))
	r.With(create).Method("POST", "/tax-groups", httpjson.Handler(h.createGroup))
	r.With(edit).Method("PUT", "/tax-groups/{id}", httpjson.Handler(h.updateGroup))
	r.With(del).Method("DELETE", "/tax-groups/{id}", httpjson.Handler(h.deleteGroup))

	// Reference data and the calculator are needed by anyone writing sales
	// or purchase documents, so they only need a session in the business.
	r.Method("GET", "/tax/transaction-codes", httpjson.Handler(h.transactionCodes))
	r.Method("GET", "/tax/pph-object-codes", httpjson.Handler(h.objectCodes))
	r.Method("POST", "/tax/calculate", httpjson.Handler(h.calculate))
}

type taxReq struct {
	Code               string     `json:"code"`
	Name               string     `json:"name"`
	Kind               string     `json:"kind"`
	Rate               money.D    `json:"rate"`
	IsWithholding      *bool      `json:"is_withholding"`
	OtherBaseNum       int32      `json:"other_base_num"`
	OtherBaseDen       int32      `json:"other_base_den"`
	SalesAccountKey    string     `json:"sales_account_key"`
	SalesAccountID     *uuid.UUID `json:"sales_account_id"`
	PurchaseAccountKey string     `json:"purchase_account_key"`
	PurchaseAccountID  *uuid.UUID `json:"purchase_account_id"`
	PphObjectCode      string     `json:"pph_object_code"`
	PphObjectName      string     `json:"pph_object_name"`
	EffectiveFrom      datex.Date `json:"effective_from"`
	EffectiveTo        datex.Date `json:"effective_to"`
	Description        string     `json:"description"`
	IsArchived         bool       `json:"is_archived"`
}

func knownMappingKey(k string) bool {
	for _, m := range ledger.MappingKeys {
		if m.Key == k {
			return true
		}
	}
	return false
}

func (h *handlers) normalize(r *http.Request, q dbx.Querier, req *taxReq) (sqlc.UpdateTaxParams, error) {
	b := tenancy.From(r.Context())
	f := map[string]string{}
	req.Code, req.Name = strings.TrimSpace(req.Code), strings.TrimSpace(req.Name)
	if req.Code == "" {
		f["code"] = "required"
	}
	if req.Name == "" {
		f["name"] = "required"
	}
	if !contains(Kinds, req.Kind) {
		f["kind"] = "invalid_kind"
	}
	if req.Rate.IsNegative() || req.Rate.GreaterThan(money.Hundred) {
		f["rate"] = "invalid_rate"
	}
	if (req.OtherBaseNum == 0) != (req.OtherBaseDen == 0) || req.OtherBaseNum < 0 || req.OtherBaseNum > req.OtherBaseDen {
		f["other_base_num"] = "invalid_ratio"
	}
	wh := !IsVAT(req.Kind)
	if req.IsWithholding != nil {
		wh = *req.IsWithholding
	}
	if IsVAT(req.Kind) && wh {
		f["is_withholding"] = "vat_not_withholding"
	}
	def := DefaultAccountKeys[req.Kind]
	if req.SalesAccountKey == "" {
		req.SalesAccountKey = def.Sales
	}
	if req.PurchaseAccountKey == "" {
		req.PurchaseAccountKey = def.Purchase
	}
	for field, k := range map[string]string{"sales_account_key": req.SalesAccountKey, "purchase_account_key": req.PurchaseAccountKey} {
		if k != "" && !knownMappingKey(k) {
			f[field] = "unknown_mapping_key"
		}
	}
	qs := sqlc.New(q)
	for field, id := range map[string]*uuid.UUID{"sales_account_id": req.SalesAccountID, "purchase_account_id": req.PurchaseAccountID} {
		if id == nil {
			continue
		}
		if a, err := qs.GetAccount(r.Context(), sqlc.GetAccountParams{BusinessID: b.ID, ID: *id}); err != nil || a.IsHeader {
			f[field] = "invalid_account"
		}
	}
	if req.PphObjectCode != "" {
		if IsVAT(req.Kind) {
			f["pph_object_code"] = "not_for_vat"
		} else if oc, ok := ObjectCodeByCode(req.PphObjectCode); !ok {
			f["pph_object_code"] = "unknown_object_code"
		} else if req.PphObjectName == "" {
			req.PphObjectName = oc.Name
		}
	}
	if !req.EffectiveFrom.IsZero() && !req.EffectiveTo.IsZero() && req.EffectiveTo.Before(req.EffectiveFrom.Time) {
		f["effective_to"] = "before_effective_from"
	}
	if len(f) > 0 {
		return sqlc.UpdateTaxParams{}, httpjson.Invalid(f)
	}
	return sqlc.UpdateTaxParams{
		BusinessID: b.ID, Code: req.Code, Name: req.Name, Kind: req.Kind, Rate: req.Rate, IsWithholding: wh,
		OtherBaseNum: req.OtherBaseNum, OtherBaseDen: req.OtherBaseDen, SalesAccountKey: req.SalesAccountKey,
		SalesAccountID: req.SalesAccountID, PurchaseAccountKey: req.PurchaseAccountKey, PurchaseAccountID: req.PurchaseAccountID,
		PphObjectCode: req.PphObjectCode, PphObjectName: req.PphObjectName, EffectiveFrom: req.EffectiveFrom.Ptr(),
		EffectiveTo: req.EffectiveTo.Ptr(), Description: req.Description, IsArchived: req.IsArchived,
	}, nil
}

func taxCodeTaken(err error) error {
	if dbx.IsUniqueViolation(err) {
		return httpjson.Conflict("code_taken", "a tax with this code already exists")
	}
	return err
}

func (h *handlers) listTaxes(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListTaxes(r.Context(), sqlc.ListTaxesParams{
		BusinessID: tenancy.From(r.Context()).ID, IncludeArchived: r.URL.Query().Get("archived") == "true"})
	if err != nil {
		return err
	}
	if d := r.URL.Query().Get("date"); d != "" {
		on, err := time.Parse(datex.Layout, d)
		if err != nil {
			return httpjson.Invalid(map[string]string{"date": "invalid_date"})
		}
		out := rows[:0]
		for _, t := range rows {
			if EffectiveOn(t, on) {
				out = append(out, t)
			}
		}
		rows = out
	}
	used, err := TaxesInUse(r.Context(), h.d.Pool, tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	views := make([]TaxView, len(rows))
	for i, t := range rows {
		views[i] = TaxView{Tax: t, InUse: used[t.ID]}
	}
	httpjson.OK(w, views)
	return nil
}

// TaxView is a tax in GET /taxes. InUse is true when a tax group, item,
// document line or withholding row references it (it can then only be
// archived, not deleted).
type TaxView struct {
	sqlc.Tax
	InUse bool `json:"in_use"`
}

// TaxesInUse returns the ids of the business's taxes that anything references.
func TaxesInUse(ctx context.Context, q dbx.Querier, businessID uuid.UUID) (map[uuid.UUID]bool, error) {
	parts := []string{
		"SELECT sales_tax_id FROM items WHERE business_id = $1",
		"SELECT purchase_tax_id FROM items WHERE business_id = $1",
		"SELECT unnest(tax_ids) FROM tax_groups WHERE business_id = $1",
	}
	for _, t := range []string{"sales_quote_lines", "sales_order_lines", "delivery_lines", "sales_invoice_lines", "sales_return_lines",
		"purchase_order_lines", "purchase_bill_lines", "expense_lines"} {
		parts = append(parts, "SELECT unnest(tax_ids) FROM "+t+" WHERE business_id = $1")
	}
	for _, t := range []string{"purchase_bill_taxes", "purchase_withholdings", "expense_withholdings", "sales_withholdings"} {
		parts = append(parts, "SELECT tax_id FROM "+t+" WHERE business_id = $1")
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT id FROM (`+strings.Join(parts, " UNION ")+`) s(id) WHERE id IS NOT NULL`, businessID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (h *handlers) getTax(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	t, err := sqlc.New(h.d.Pool).GetTax(r.Context(), sqlc.GetTaxParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	httpjson.OK(w, t)
	return nil
}

func (h *handlers) createTax(w http.ResponseWriter, r *http.Request) error {
	var req taxReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var t sqlc.Tax
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		p, err := h.normalize(r, tx, &req)
		if err != nil {
			return err
		}
		t, err = sqlc.New(tx).InsertTax(ctx, sqlc.InsertTaxParams{
			BusinessID: p.BusinessID, Code: p.Code, Name: p.Name, Kind: p.Kind, Rate: p.Rate, IsWithholding: p.IsWithholding,
			OtherBaseNum: p.OtherBaseNum, OtherBaseDen: p.OtherBaseDen, SalesAccountKey: p.SalesAccountKey,
			SalesAccountID: p.SalesAccountID, PurchaseAccountKey: p.PurchaseAccountKey, PurchaseAccountID: p.PurchaseAccountID,
			PphObjectCode: p.PphObjectCode, PphObjectName: p.PphObjectName, EffectiveFrom: p.EffectiveFrom,
			EffectiveTo: p.EffectiveTo, Description: p.Description,
		})
		if err != nil {
			return taxCodeTaken(err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "tax", EntityID: t.ID, Summary: t.Code + " " + t.Rate.String() + "%"})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, t)
	return nil
}

func (h *handlers) updateTax(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req taxReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var t sqlc.Tax
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		p, err := h.normalize(r, tx, &req)
		if err != nil {
			return err
		}
		p.ID = id
		t, err = sqlc.New(tx).UpdateTax(ctx, p)
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		if err != nil {
			return taxCodeTaken(err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "tax", EntityID: t.ID, Summary: t.Code + " " + t.Rate.String() + "%"})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, t)
	return nil
}

func (h *handlers) deleteTax(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		var inGroup bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tax_groups WHERE business_id = $1 AND $2 = ANY(tax_ids))`, b.ID, id).Scan(&inGroup); err != nil {
			return err
		}
		if inGroup {
			return httpjson.Conflict("tax_in_use", "this tax is in a tax group; archive it instead")
		}
		n, err := sqlc.New(tx).DeleteTax(ctx, sqlc.DeleteTaxParams{BusinessID: b.ID, ID: id})
		if err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Conflict("tax_in_use", "this tax is used by items or documents; archive it instead")
			}
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "tax", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

type groupReq struct {
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	TaxIDs     []uuid.UUID `json:"tax_ids"`
	IsArchived bool        `json:"is_archived"`
}

func (h *handlers) checkGroup(r *http.Request, q dbx.Querier, req *groupReq) error {
	f := map[string]string{}
	req.Code, req.Name = strings.TrimSpace(req.Code), strings.TrimSpace(req.Name)
	if req.Code == "" {
		f["code"] = "required"
	}
	if req.Name == "" {
		f["name"] = "required"
	}
	if len(req.TaxIDs) < 2 {
		f["tax_ids"] = "at_least_two"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	m, err := Load(r.Context(), q, req.TaxIDs, time.Time{}, "tax_ids")
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range m {
		if IsVAT(t.Kind) {
			if seen[t.Kind] {
				return httpjson.Invalid(map[string]string{"tax_ids": "duplicate_vat"})
			}
			seen[t.Kind] = true
		}
	}
	if len(m) != len(req.TaxIDs) {
		return httpjson.Invalid(map[string]string{"tax_ids": "duplicate_tax"})
	}
	return nil
}

func groupCodeTaken(err error) error {
	if dbx.IsUniqueViolation(err) {
		return httpjson.Conflict("code_taken", "a tax group with this code already exists")
	}
	return err
}

func (h *handlers) listGroups(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListTaxGroups(r.Context(), sqlc.ListTaxGroupsParams{
		BusinessID: tenancy.From(r.Context()).ID, IncludeArchived: r.URL.Query().Get("archived") == "true"})
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) createGroup(w http.ResponseWriter, r *http.Request) error {
	var req groupReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var g sqlc.TaxGroup
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		if err := h.checkGroup(r, tx, &req); err != nil {
			return err
		}
		var err error
		g, err = sqlc.New(tx).InsertTaxGroup(ctx, sqlc.InsertTaxGroupParams{BusinessID: tenancy.From(ctx).ID, Code: req.Code, Name: req.Name, TaxIds: req.TaxIDs})
		if err != nil {
			return groupCodeTaken(err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "tax_group", EntityID: g.ID, Summary: g.Code})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, g)
	return nil
}

func (h *handlers) updateGroup(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req groupReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var g sqlc.TaxGroup
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		if err := h.checkGroup(r, tx, &req); err != nil {
			return err
		}
		var err error
		g, err = sqlc.New(tx).UpdateTaxGroup(ctx, sqlc.UpdateTaxGroupParams{BusinessID: tenancy.From(ctx).ID, ID: id, Code: req.Code,
			Name: req.Name, TaxIds: req.TaxIDs, IsArchived: req.IsArchived})
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		if err != nil {
			return groupCodeTaken(err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "tax_group", EntityID: g.ID, Summary: g.Code})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, g)
	return nil
}

func (h *handlers) deleteGroup(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	ctx := r.Context()
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).DeleteTaxGroup(ctx, sqlc.DeleteTaxGroupParams{BusinessID: tenancy.From(ctx).ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "tax_group", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

func (h *handlers) transactionCodes(w http.ResponseWriter, r *http.Request) error {
	httpjson.OK(w, map[string]any{
		"codes":                      TransactionCodes,
		"sales_transaction_types":    SalesTransactionTypes,
		"purchase_transaction_types": PurchaseTransactionTypes,
	})
	return nil
}

func (h *handlers) objectCodes(w http.ResponseWriter, r *http.Request) error {
	kind := r.URL.Query().Get("kind")
	out := []ObjectCode{}
	for _, c := range ObjectCodes {
		if kind == "" || c.Kind == kind {
			out = append(out, c)
		}
	}
	httpjson.OK(w, out)
	return nil
}

// CalcLine is a line of POST /tax/calculate. Taxes come from tax_ids and/or
// a tax group.
type CalcLine struct {
	Qty        money.D     `json:"qty"`
	UnitPrice  money.D     `json:"unit_price"`
	Discount   Discount    `json:"discount"`
	TaxIDs     []uuid.UUID `json:"tax_ids"`
	TaxGroupID *uuid.UUID  `json:"tax_group_id"`
}

// CalcRequest is the body of POST /tax/calculate.
type CalcRequest struct {
	Date             datex.Date `json:"date"`
	PricesIncludeTax bool       `json:"prices_include_tax"`
	TransactionCode  string     `json:"transaction_code"`
	Discount         Discount   `json:"discount"`
	Lines            []CalcLine `json:"lines"`
}

func (h *handlers) calculate(w http.ResponseWriter, r *http.Request) error {
	var req CalcRequest
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	in := Input{PricesIncludeTax: req.PricesIncludeTax, TransactionCode: req.TransactionCode, Discount: req.Discount}
	for _, l := range req.Lines {
		ids := append([]uuid.UUID{}, l.TaxIDs...)
		if l.TaxGroupID != nil {
			g, err := GroupTaxIDs(ctx, h.d.Pool, *l.TaxGroupID)
			if err != nil {
				return err
			}
			ids = append(ids, g...)
		}
		rates, err := Rates(ctx, h.d.Pool, ids, req.Date.Time)
		if err != nil {
			return err
		}
		in.Lines = append(in.Lines, LineInput{Qty: l.Qty, UnitPrice: l.UnitPrice, Discount: l.Discount, Taxes: rates})
	}
	if err := Validate(in); err != nil {
		var ie *InputError
		if errors.As(err, &ie) {
			return httpjson.Invalid(map[string]string{ie.Field: ie.Code})
		}
		return err
	}
	httpjson.OK(w, Calculate(in))
	return nil
}
