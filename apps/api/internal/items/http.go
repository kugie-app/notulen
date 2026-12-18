package items

import (
	"context"
	"fmt"
	"github.com/kugie-app/notulen/apps/api/internal/coretax"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.OnBusinessCreated("units", Seed)
	app.Register(app.Module{Name: "items", Mount: Mount})
	app.SyncTable("items", "units", "item_categories")
	shapes.TableModule["items"] = tenancy.ModInventory
	shapes.TableModule["units"] = tenancy.ModInventory
	shapes.TableModule["item_categories"] = tenancy.ModInventory
}

type handlers struct{ d *app.Deps }

// Mount adds /units, /item-categories and /items.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModInventory, tenancy.View)
	create := tenancy.Require(tenancy.ModInventory, tenancy.Create)
	edit := tenancy.Require(tenancy.ModInventory, tenancy.Edit)
	del := tenancy.Require(tenancy.ModInventory, tenancy.Delete)

	r.With(view).Method("GET", "/units", httpjson.Handler(h.listUnits))
	r.With(view).Method("GET", "/units/coretax-codes", httpjson.Handler(h.coretaxUnits))
	r.With(create).Method("POST", "/units", httpjson.Handler(h.createUnit))
	r.With(edit).Method("PUT", "/units/{id}", httpjson.Handler(h.updateUnit))
	r.With(del).Method("DELETE", "/units/{id}", httpjson.Handler(h.deleteUnit))

	r.With(view).Method("GET", "/item-categories", httpjson.Handler(h.listCategories))
	r.With(create).Method("POST", "/item-categories", httpjson.Handler(h.createCategory))
	r.With(edit).Method("PUT", "/item-categories/{id}", httpjson.Handler(h.updateCategory))
	r.With(del).Method("DELETE", "/item-categories/{id}", httpjson.Handler(h.deleteCategory))

	r.With(view).Method("GET", "/items/coretax-codes", httpjson.Handler(h.coretaxCodes))
	r.With(view).Method("GET", "/items", httpjson.Handler(h.listItems))
	r.With(create).Method("POST", "/items", httpjson.Handler(h.createItem))
	r.With(view).Method("GET", "/items/{id}", httpjson.Handler(h.getItem))
	r.With(edit).Method("PUT", "/items/{id}", httpjson.Handler(h.updateItem))
	r.With(del).Method("DELETE", "/items/{id}", httpjson.Handler(h.deleteItem))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

func inUse(err error, what string) error {
	if dbx.IsForeignKeyViolation(err) {
		return httpjson.Conflict(what+"_in_use", "this "+strings.ReplaceAll(what, "_", " ")+" is in use; archive it instead")
	}
	return err
}

func taken(err error, what string) error {
	if dbx.IsUniqueViolation(err) {
		return httpjson.Conflict("code_taken", "a "+strings.ReplaceAll(what, "_", " ")+" with this code or name already exists")
	}
	return err
}

// --- units ---

type unitReq struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	IsArchived bool   `json:"is_archived"`
	// CoretaxUnitCode is the DJP unit code (coretax.Units, e.g. "UM.0021");
	// null or "" clears it.
	CoretaxUnitCode *string `json:"coretax_unit_code"`
}

func (u *unitReq) validate() error {
	u.Code, u.Name = strings.TrimSpace(u.Code), strings.TrimSpace(u.Name)
	f := map[string]string{}
	if u.Code == "" {
		f["code"] = "required"
	}
	if u.CoretaxUnitCode != nil {
		v := strings.ToUpper(strings.TrimSpace(*u.CoretaxUnitCode))
		if v == "" {
			u.CoretaxUnitCode = nil
		} else if _, ok := coretax.UnitByCode(v); !ok {
			f["coretax_unit_code"] = "invalid_unit"
		} else {
			u.CoretaxUnitCode = &v
		}
	}
	if u.Name == "" {
		u.Name = u.Code
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

func (h *handlers) listUnits(w http.ResponseWriter, r *http.Request) error {
	archived, err := ArchivedFilter(r)
	if err != nil {
		return err
	}
	rows, err := sqlc.New(h.d.Pool).ListUnits(r.Context(), sqlc.ListUnitsParams{BusinessID: tenancy.From(r.Context()).ID, Archived: archived})
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) createUnit(w http.ResponseWriter, r *http.Request) error {
	var req unitReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx := r.Context()
	var u sqlc.Unit
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		u, err = sqlc.New(tx).InsertUnit(ctx, sqlc.InsertUnitParams{BusinessID: tenancy.From(ctx).ID, Code: req.Code, Name: req.Name, CoretaxUnitCode: req.CoretaxUnitCode})
		if err != nil {
			return taken(err, "unit")
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "unit", EntityID: u.ID, Summary: u.Code})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, u)
	return nil
}

func (h *handlers) updateUnit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req unitReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx := r.Context()
	var u sqlc.Unit
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		u, err = sqlc.New(tx).UpdateUnit(ctx, sqlc.UpdateUnitParams{BusinessID: tenancy.From(ctx).ID, ID: id, Code: req.Code, Name: req.Name, IsArchived: req.IsArchived, CoretaxUnitCode: req.CoretaxUnitCode})
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		if err != nil {
			return taken(err, "unit")
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "unit", EntityID: u.ID, Summary: u.Code})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, u)
	return nil
}

func (h *handlers) deleteUnit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).DeleteUnit(ctx, sqlc.DeleteUnitParams{BusinessID: tenancy.From(ctx).ID, ID: id})
		if err != nil {
			return inUse(err, "unit")
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "unit", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

// coretaxUnits lists the DJP unit codes a unit can map to.
func (h *handlers) coretaxUnits(w http.ResponseWriter, r *http.Request) error {
	httpjson.OK(w, coretax.Units)
	return nil
}

// ArchivedFilter reads ?archived: "1"/"true" only archived rows, "0"/"false"
// only active ones; absent or "all" returns both (nil).
func ArchivedFilter(r *http.Request) (*bool, error) {
	switch r.URL.Query().Get("archived") {
	case "", "all":
		return nil, nil
	case "1", "true":
		v := true
		return &v, nil
	case "0", "false":
		v := false
		return &v, nil
	}
	return nil, httpjson.Invalid(map[string]string{"archived": "invalid"})
}

// --- categories ---

type categoryReq struct {
	Name       string `json:"name"`
	IsArchived bool   `json:"is_archived"`
}

func (h *handlers) listCategories(w http.ResponseWriter, r *http.Request) error {
	archived, err := ArchivedFilter(r)
	if err != nil {
		return err
	}
	rows, err := sqlc.New(h.d.Pool).ListItemCategories(r.Context(), sqlc.ListItemCategoriesParams{BusinessID: tenancy.From(r.Context()).ID, Archived: archived})
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) createCategory(w http.ResponseWriter, r *http.Request) error {
	var req categoryReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if req.Name = strings.TrimSpace(req.Name); req.Name == "" {
		return httpjson.Invalid(map[string]string{"name": "required"})
	}
	ctx := r.Context()
	var c sqlc.ItemCategory
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		c, err = sqlc.New(tx).InsertItemCategory(ctx, sqlc.InsertItemCategoryParams{BusinessID: tenancy.From(ctx).ID, Name: req.Name})
		if err != nil {
			return taken(err, "item_category")
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "item_category", EntityID: c.ID, Summary: c.Name})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, c)
	return nil
}

func (h *handlers) updateCategory(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req categoryReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if req.Name = strings.TrimSpace(req.Name); req.Name == "" {
		return httpjson.Invalid(map[string]string{"name": "required"})
	}
	ctx := r.Context()
	var c sqlc.ItemCategory
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		c, err = sqlc.New(tx).UpdateItemCategory(ctx, sqlc.UpdateItemCategoryParams{BusinessID: tenancy.From(ctx).ID, ID: id, Name: req.Name, IsArchived: req.IsArchived})
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		if err != nil {
			return taken(err, "item_category")
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "item_category", EntityID: c.ID, Summary: c.Name})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, c)
	return nil
}

func (h *handlers) deleteCategory(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).DeleteItemCategory(ctx, sqlc.DeleteItemCategoryParams{BusinessID: tenancy.From(ctx).ID, ID: id})
		if err != nil {
			return inUse(err, "item_category")
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "item_category", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

// --- items ---

// UnitReq is a secondary unit: 1 unit = factor × base unit.
type UnitReq struct {
	UnitID    uuid.UUID           `json:"unit_id"`
	Factor    money.D             `json:"factor"`
	SellPrice decimal.NullDecimal `json:"sell_price"`
}

// ItemReq is the body of POST and PUT /items.
type ItemReq struct {
	Code               string     `json:"code"`
	Name               string     `json:"name"`
	Description        string     `json:"description"`
	Type               string     `json:"type"`
	CategoryID         *uuid.UUID `json:"category_id"`
	UnitID             *uuid.UUID `json:"unit_id"`
	Units              []UnitReq  `json:"units"`
	SKU                string     `json:"sku"`
	Barcode            string     `json:"barcode"`
	SellPrice          money.D    `json:"sell_price"`
	BuyPrice           money.D    `json:"buy_price"`
	SalesTaxID         *uuid.UUID `json:"sales_tax_id"`
	PurchaseTaxID      *uuid.UUID `json:"purchase_tax_id"`
	CoretaxCode        string     `json:"coretax_code"`
	CoretaxKind        string     `json:"coretax_kind"`
	IncomeAccountID    *uuid.UUID `json:"income_account_id"`
	ExpenseAccountID   *uuid.UUID `json:"expense_account_id"`
	InventoryAccountID *uuid.UUID `json:"inventory_account_id"`
	COGSAccountID      *uuid.UUID `json:"cogs_account_id"`
	CostingMethod      string     `json:"costing_method"`
	TrackStock         *bool      `json:"track_stock"`
	MinStock           money.D    `json:"min_stock"`
	IsArchived         bool       `json:"is_archived"`
}

// ItemView is an item with its secondary units.
type ItemView struct {
	sqlc.Item
	Units []sqlc.ListItemUnitsRow `json:"units"`
}

var sixDigits = regexp.MustCompile(`^[0-9]{6}$`)

func exists(ctx context.Context, q dbx.Querier, table string, businessID, id uuid.UUID) bool {
	var ok bool
	_ = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE business_id = $1 AND id = $2)`, businessID, id).Scan(&ok)
	return ok
}

func (req *ItemReq) normalize(ctx context.Context, q dbx.Querier) (sqlc.UpdateItemParams, error) {
	b := tenancy.From(ctx)
	f := map[string]string{}
	req.Code, req.Name = strings.TrimSpace(req.Code), strings.TrimSpace(req.Name)
	if req.Name == "" {
		f["name"] = "required"
	}
	if req.Type == "" {
		req.Type = TypeInventory
	}
	switch req.Type {
	case TypeInventory, TypeNonInventory, TypeService:
	default:
		f["type"] = "invalid_type"
	}
	if req.CostingMethod == "" {
		req.CostingMethod = "average"
	}
	if req.CostingMethod != "average" && req.CostingMethod != "fifo" {
		f["costing_method"] = "invalid_costing_method"
	}
	track := req.Type == TypeInventory
	if req.TrackStock != nil {
		track = *req.TrackStock && req.Type == TypeInventory
	}
	if req.CoretaxKind == "" {
		req.CoretaxKind = "goods"
		if req.Type == TypeService {
			req.CoretaxKind = "service"
		}
	}
	if req.CoretaxKind != "goods" && req.CoretaxKind != "service" {
		f["coretax_kind"] = "invalid_coretax_kind"
	}
	req.CoretaxCode = strings.TrimSpace(req.CoretaxCode)
	if req.CoretaxCode != "" && !sixDigits.MatchString(req.CoretaxCode) {
		f["coretax_code"] = "invalid_coretax_code"
	} else if req.CoretaxCode != "" && f["coretax_kind"] == "" {
		if _, ok := coretax.GoodsServiceCode(coretaxKind(req.CoretaxKind), req.CoretaxCode); !ok {
			f["coretax_code"] = "unknown_coretax_code"
		}
	}
	if req.SellPrice.IsNegative() {
		f["sell_price"] = "negative"
	}
	if req.BuyPrice.IsNegative() {
		f["buy_price"] = "negative"
	}
	if req.MinStock.IsNegative() {
		f["min_stock"] = "negative"
	}
	ref := func(field, table string, id *uuid.UUID) {
		if id != nil && !exists(ctx, q, table, b.ID, *id) {
			f[field] = "not_found"
		}
	}
	ref("category_id", "item_categories", req.CategoryID)
	ref("unit_id", "units", req.UnitID)
	ref("sales_tax_id", "taxes", req.SalesTaxID)
	ref("purchase_tax_id", "taxes", req.PurchaseTaxID)
	qs := sqlc.New(q)
	for field, id := range map[string]*uuid.UUID{"income_account_id": req.IncomeAccountID, "expense_account_id": req.ExpenseAccountID,
		"inventory_account_id": req.InventoryAccountID, "cogs_account_id": req.COGSAccountID} {
		if id == nil {
			continue
		}
		a, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: *id})
		if err != nil || a.IsHeader {
			f[field] = "invalid_account"
		} else if field == "inventory_account_id" && a.Category != "inventory" {
			f[field] = "not_inventory_account"
		}
	}
	seen := map[uuid.UUID]bool{}
	for i, u := range req.Units {
		p := fmt.Sprintf("units.%d.", i)
		if !exists(ctx, q, "units", b.ID, u.UnitID) {
			f[p+"unit_id"] = "not_found"
		}
		if req.UnitID != nil && u.UnitID == *req.UnitID || seen[u.UnitID] {
			f[p+"unit_id"] = "duplicate_unit"
		}
		seen[u.UnitID] = true
		if !u.Factor.IsPositive() {
			f[p+"factor"] = "must_be_positive"
		}
	}
	if len(req.Units) > 0 && req.UnitID == nil {
		f["unit_id"] = "required_with_units"
	}
	if len(f) > 0 {
		return sqlc.UpdateItemParams{}, httpjson.Invalid(f)
	}
	return sqlc.UpdateItemParams{
		BusinessID: b.ID, Code: req.Code, Name: req.Name, Description: req.Description, Type: req.Type,
		CategoryID: req.CategoryID, UnitID: req.UnitID, Sku: strings.TrimSpace(req.SKU), Barcode: strings.TrimSpace(req.Barcode),
		SellPrice: money.Round2(req.SellPrice), BuyPrice: money.Round2(req.BuyPrice), SalesTaxID: req.SalesTaxID,
		PurchaseTaxID: req.PurchaseTaxID, CoretaxCode: req.CoretaxCode, CoretaxKind: req.CoretaxKind,
		IncomeAccountID: req.IncomeAccountID, ExpenseAccountID: req.ExpenseAccountID, InventoryAccountID: req.InventoryAccountID,
		CogsAccountID: req.COGSAccountID, CostingMethod: req.CostingMethod, TrackStock: track, MinStock: req.MinStock.Round(4),
		IsArchived: req.IsArchived,
	}, nil
}

func saveUnits(ctx context.Context, q dbx.Querier, itemID uuid.UUID, units []UnitReq) error {
	qs := sqlc.New(q)
	if err := qs.DeleteItemUnits(ctx, itemID); err != nil {
		return err
	}
	for _, u := range units {
		if err := qs.InsertItemUnit(ctx, sqlc.InsertItemUnitParams{ItemID: itemID, BusinessID: tenancy.From(ctx).ID,
			UnitID: u.UnitID, Factor: u.Factor.Round(4), SellPrice: u.SellPrice}); err != nil {
			return err
		}
	}
	return nil
}

func view(ctx context.Context, q dbx.Querier, it sqlc.Item) (ItemView, error) {
	u, err := sqlc.New(q).ListItemUnits(ctx, it.ID)
	return ItemView{Item: it, Units: u}, err
}

func nextItemCode(ctx context.Context, q dbx.Querier) (string, error) {
	b := tenancy.From(ctx)
	for range 1000 {
		var n int
		if err := q.QueryRow(ctx, `
			INSERT INTO number_sequences (business_id, doc_type, period, last_value) VALUES ($1, 'item_code', '', 1)
			ON CONFLICT (business_id, doc_type, period) DO UPDATE SET last_value = number_sequences.last_value + 1
			RETURNING last_value`, b.ID).Scan(&n); err != nil {
			return "", err
		}
		code := fmt.Sprintf("ITEM-%04d", n)
		var used bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE business_id = $1 AND code = $2)`, b.ID, code).Scan(&used); err != nil {
			return "", err
		}
		if !used {
			return code, nil
		}
	}
	return "", fmt.Errorf("items: no free code")
}

func (h *handlers) createItem(w http.ResponseWriter, r *http.Request) error {
	var req ItemReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var out ItemView
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		out, err = Create(ctx, tx, req)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, out)
	return nil
}

// Create validates req and creates an item (with its secondary units) for
// the business in ctx, recording it in the audit trail. POST /items and the
// importers use it.
func Create(ctx context.Context, q dbx.Querier, req ItemReq) (ItemView, error) {
	p, err := req.normalize(ctx, q)
	if err != nil {
		return ItemView{}, err
	}
	if p.Code == "" {
		if p.Code, err = nextItemCode(ctx, q); err != nil {
			return ItemView{}, err
		}
	}
	it, err := sqlc.New(q).InsertItem(ctx, sqlc.InsertItemParams{
		BusinessID: p.BusinessID, Code: p.Code, Name: p.Name, Description: p.Description, Type: p.Type,
		CategoryID: p.CategoryID, UnitID: p.UnitID, Sku: p.Sku, Barcode: p.Barcode, SellPrice: p.SellPrice,
		BuyPrice: p.BuyPrice, SalesTaxID: p.SalesTaxID, PurchaseTaxID: p.PurchaseTaxID, CoretaxCode: p.CoretaxCode,
		CoretaxKind: p.CoretaxKind, IncomeAccountID: p.IncomeAccountID, ExpenseAccountID: p.ExpenseAccountID,
		InventoryAccountID: p.InventoryAccountID, CogsAccountID: p.CogsAccountID, CostingMethod: p.CostingMethod,
		TrackStock: p.TrackStock, MinStock: p.MinStock,
	})
	if err != nil {
		return ItemView{}, taken(err, "item")
	}
	if err := saveUnits(ctx, q, it.ID, req.Units); err != nil {
		return ItemView{}, err
	}
	out, err := view(ctx, q, it)
	if err != nil {
		return out, err
	}
	return out, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "item", EntityID: it.ID, Summary: it.Code + " " + it.Name})
}

func (h *handlers) updateItem(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req ItemReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var out ItemView
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		cur, err := Get(ctx, tx, id)
		if err != nil {
			return err
		}
		p, err := req.normalize(ctx, tx)
		if err != nil {
			return err
		}
		if p.Code == "" {
			p.Code = cur.Code
		}
		moved, err := sqlc.New(tx).ItemHasMoves(ctx, sqlc.ItemHasMovesParams{BusinessID: cur.BusinessID, ItemID: id})
		if err != nil {
			return err
		}
		if moved && (p.CostingMethod != cur.CostingMethod || p.TrackStock != cur.TrackStock || p.Type != cur.Type ||
			!sameID(p.UnitID, cur.UnitID)) {
			return httpjson.Conflict("item_has_stock", "type, base unit, stock tracking and costing method can't change after stock has moved")
		}
		p.ID = id
		it, err := sqlc.New(tx).UpdateItem(ctx, p)
		if err != nil {
			return taken(err, "item")
		}
		if err := saveUnits(ctx, tx, it.ID, req.Units); err != nil {
			return err
		}
		if out, err = view(ctx, tx, it); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "item", EntityID: it.ID, Summary: it.Code + " " + it.Name})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (h *handlers) getItem(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	it, err := Get(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	out, err := view(r.Context(), h.d.Pool, it)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) listItems(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	p := sqlc.ListItemsParams{BusinessID: tenancy.From(r.Context()).ID, IncludeArchived: q.Get("archived") == "true",
		Lim: int32(limit), Off: int32(offset)}
	if v := q.Get("type"); v != "" {
		p.Type = &v
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		p.Search = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListItems(r.Context(), p)
	if err != nil {
		return err
	}
	out, err := withUnits(r.Context(), h.d.Pool, rows)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

// withUnits attaches each item's secondary units with one query.
func withUnits(ctx context.Context, q dbx.Querier, rows []sqlc.Item) ([]ItemView, error) {
	out := make([]ItemView, len(rows))
	ids := make([]uuid.UUID, len(rows))
	idx := make(map[uuid.UUID]int, len(rows))
	for i, it := range rows {
		out[i] = ItemView{Item: it, Units: []sqlc.ListItemUnitsRow{}}
		ids[i] = it.ID
		idx[it.ID] = i
	}
	if len(rows) == 0 {
		return out, nil
	}
	urows, err := q.Query(ctx, `SELECT iu.item_id, iu.business_id, iu.unit_id, iu.factor, iu.sell_price, u.code, u.name
		FROM item_units iu JOIN units u ON u.id = iu.unit_id
		WHERE iu.business_id = $1 AND iu.item_id = ANY($2) ORDER BY iu.item_id, iu.factor`, tenancy.From(ctx).ID, ids)
	if err != nil {
		return nil, err
	}
	defer urows.Close()
	for urows.Next() {
		var u sqlc.ListItemUnitsRow
		if err := urows.Scan(&u.ItemID, &u.BusinessID, &u.UnitID, &u.Factor, &u.SellPrice, &u.UnitCode, &u.UnitName); err != nil {
			return nil, err
		}
		i := idx[u.ItemID]
		out[i].Units = append(out[i].Units, u)
	}
	return out, urows.Err()
}

func (h *handlers) deleteItem(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		moved, err := q.ItemHasMoves(ctx, sqlc.ItemHasMovesParams{BusinessID: b.ID, ItemID: id})
		if err != nil {
			return err
		}
		if moved {
			return httpjson.Conflict("item_in_use", "this item has stock movements; archive it instead")
		}
		n, err := q.DeleteItem(ctx, sqlc.DeleteItemParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return inUse(err, "item")
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "item", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

func coretaxKind(k string) coretax.ItemKind {
	if k == "service" {
		return coretax.Services
	}
	return coretax.Goods
}

// coretaxCodes serves the DJP goods/service reference list for the item form:
// GET /items/coretax-codes?kind=goods|service&q=.
func (h *handlers) coretaxCodes(w http.ResponseWriter, r *http.Request) error {
	httpjson.OK(w, coretax.SearchGoodsServiceCodes(coretaxKind(r.URL.Query().Get("kind")), r.URL.Query().Get("q"), 50))
	return nil
}
