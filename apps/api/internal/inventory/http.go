package inventory

import (
	"context"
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
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.OnBusinessCreated("warehouses", Seed)
	app.Register(app.Module{Name: "inventory", Mount: Mount})
	app.SyncTable("warehouses", "stock_balances")
	shapes.TableModule["warehouses"] = tenancy.ModInventory
	shapes.TableModule["stock_balances"] = tenancy.ModInventory
}

// Seed creates the default warehouse "Gudang Utama" and the settings row.
func Seed(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	if _, err := sqlc.New(q).InsertWarehouse(ctx, sqlc.InsertWarehouseParams{BusinessID: businessID, Code: "UTAMA", Name: "Gudang Utama", IsDefault: true}); err != nil {
		return err
	}
	return sqlc.New(q).UpsertInventorySettings(ctx, sqlc.UpsertInventorySettingsParams{BusinessID: businessID})
}

// DefaultWarehouse returns the business's default warehouse.
func DefaultWarehouse(ctx context.Context, q dbx.Querier) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM warehouses WHERE business_id = $1 AND is_default`, tenancy.From(ctx).ID).Scan(&id)
	if dbx.IsNoRows(err) {
		return id, httpjson.Conflict("no_default_warehouse", "set a default warehouse first")
	}
	return id, err
}

type handlers struct{ d *app.Deps }

// Mount adds /warehouses, /inventory/*, /stock-adjustments, /stock-transfers and /stock-counts.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModInventory, tenancy.View)
	create := tenancy.Require(tenancy.ModInventory, tenancy.Create)
	edit := tenancy.Require(tenancy.ModInventory, tenancy.Edit)
	del := tenancy.Require(tenancy.ModInventory, tenancy.Delete)

	r.With(view).Method("GET", "/warehouses", httpjson.Handler(h.listWarehouses))
	r.With(create).Method("POST", "/warehouses", httpjson.Handler(h.createWarehouse))
	r.With(edit).Method("PUT", "/warehouses/{id}", httpjson.Handler(h.updateWarehouse))
	r.With(del).Method("DELETE", "/warehouses/{id}", httpjson.Handler(h.deleteWarehouse))
	r.With(edit).Method("PUT", "/warehouses/{id}/default", httpjson.Handler(h.setDefaultWarehouse))

	r.With(view).Method("GET", "/inventory/settings", httpjson.Handler(h.getSettings))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("PUT", "/inventory/settings", httpjson.Handler(h.setSettings))
	r.With(view).Method("GET", "/inventory/stock", httpjson.Handler(h.stockOnHand))
	r.With(view).Method("GET", "/inventory/stock-card", httpjson.Handler(h.stockCard))
	r.With(view).Method("GET", "/inventory/low-stock", httpjson.Handler(h.lowStock))

	r.With(view).Method("GET", "/stock-adjustments", httpjson.Handler(h.listDocs(docTables["stock_adjustments"])))
	r.With(create).Method("POST", "/stock-adjustments", httpjson.Handler(h.createAdjustment))
	r.With(view).Method("GET", "/stock-adjustments/{id}", httpjson.Handler(h.getAdjustment))
	r.With(edit).Method("PUT", "/stock-adjustments/{id}", httpjson.Handler(h.updateAdjustment))
	r.With(del).Method("POST", "/stock-adjustments/{id}/void", httpjson.Handler(h.void(VoidAdjustment)))

	r.With(view).Method("GET", "/stock-transfers", httpjson.Handler(h.listDocs(docTables["stock_transfers"])))
	r.With(create).Method("POST", "/stock-transfers", httpjson.Handler(h.createTransfer))
	r.With(view).Method("GET", "/stock-transfers/{id}", httpjson.Handler(h.getTransfer))
	r.With(edit).Method("PUT", "/stock-transfers/{id}", httpjson.Handler(h.updateTransfer))
	r.With(edit).Method("POST", "/stock-transfers/{id}/receive", httpjson.Handler(h.receiveTransfer))
	r.With(del).Method("POST", "/stock-transfers/{id}/void", httpjson.Handler(h.void(VoidTransfer)))

	r.With(view).Method("GET", "/stock-counts", httpjson.Handler(h.listDocs(docTables["stock_counts"])))
	r.With(create).Method("POST", "/stock-counts", httpjson.Handler(h.createCount))
	r.With(view).Method("GET", "/stock-counts/{id}", httpjson.Handler(h.getCount))
	r.With(view).Method("GET", "/stock-counts/{id}/book", httpjson.Handler(h.countBook))
	r.With(edit).Method("PUT", "/stock-counts/{id}", httpjson.Handler(h.updateCount))
	r.With(edit).Method("POST", "/stock-counts/{id}/post", httpjson.Handler(h.postCount))
	r.With(del).Method("POST", "/stock-counts/{id}/void", httpjson.Handler(h.void(VoidCount)))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

// --- warehouses ---

type warehouseReq struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Address    string `json:"address"`
	IsArchived bool   `json:"is_archived"`
}

func (w *warehouseReq) validate() error {
	w.Code, w.Name = strings.TrimSpace(w.Code), strings.TrimSpace(w.Name)
	f := map[string]string{}
	if w.Code == "" {
		f["code"] = "required"
	}
	if w.Name == "" {
		f["name"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

func whTaken(err error) error {
	if dbx.IsUniqueViolation(err) {
		return httpjson.Conflict("code_taken", "a warehouse with this code already exists")
	}
	return err
}

func (h *handlers) listWarehouses(w http.ResponseWriter, r *http.Request) error {
	archived, err := items.ArchivedFilter(r)
	if err != nil {
		return err
	}
	rows, err := sqlc.New(h.d.Pool).ListWarehouses(r.Context(), sqlc.ListWarehousesParams{BusinessID: tenancy.From(r.Context()).ID, Archived: archived})
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) createWarehouse(w http.ResponseWriter, r *http.Request) error {
	var req warehouseReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx := r.Context()
	var wh sqlc.Warehouse
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		wh, err = sqlc.New(tx).InsertWarehouse(ctx, sqlc.InsertWarehouseParams{BusinessID: tenancy.From(ctx).ID, Code: req.Code, Name: req.Name, Address: req.Address})
		if err != nil {
			return whTaken(err)
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "warehouse", EntityID: wh.ID, Summary: wh.Code})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, wh)
	return nil
}

func (h *handlers) updateWarehouse(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req warehouseReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx := r.Context()
	var wh sqlc.Warehouse
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		wh, err = sqlc.New(tx).UpdateWarehouse(ctx, sqlc.UpdateWarehouseParams{BusinessID: tenancy.From(ctx).ID, ID: id, Code: req.Code,
			Name: req.Name, Address: req.Address, IsArchived: req.IsArchived})
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		if err != nil {
			return whTaken(err)
		}
		if wh.IsDefault && wh.IsArchived {
			return httpjson.Conflict("default_warehouse", "the default warehouse can't be archived")
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "warehouse", EntityID: wh.ID, Summary: wh.Code})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, wh)
	return nil
}

func (h *handlers) deleteWarehouse(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_moves WHERE business_id = $1 AND warehouse_id = $2)`, b.ID, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("warehouse_in_use", "this warehouse has stock movements; archive it instead")
		}
		n, err := sqlc.New(tx).DeleteWarehouse(ctx, sqlc.DeleteWarehouseParams{BusinessID: b.ID, ID: id})
		if err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Conflict("warehouse_in_use", "this warehouse is used by documents; archive it instead")
			}
			return err
		}
		if n == 0 {
			return httpjson.Conflict("warehouse_not_deletable", "the warehouse doesn't exist or is the default")
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "warehouse", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

// --- settings ---

type settings struct {
	AllowNegativeStock bool `json:"allow_negative_stock"`
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) error {
	v, err := AllowNegativeStock(r.Context(), h.d.Pool, tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	httpjson.OK(w, settings{v})
	return nil
}

func (h *handlers) setSettings(w http.ResponseWriter, r *http.Request) error {
	var req settings
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		if err := sqlc.New(tx).UpsertInventorySettings(ctx, sqlc.UpsertInventorySettingsParams{BusinessID: tenancy.From(ctx).ID, AllowNegativeStock: req.AllowNegativeStock}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "inventory_settings"})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, req)
	return nil
}

// --- documents ---

func (h *handlers) void(fn func(context.Context, dbx.Querier, uuid.UUID) error) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return fn(r.Context(), tx, id) }); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	}
}

func (h *handlers) createAdjustment(w http.ResponseWriter, r *http.Request) error {
	var a Adjustment
	if err := httpjson.Decode(r, &a); err != nil {
		return err
	}
	a.ID = uuid.Nil
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return SaveAdjustment(ctx, tx, &a) }); err != nil {
		return err
	}
	out, err := GetAdjustment(ctx, h.d.Pool, a.ID)
	if err != nil {
		return err
	}
	httpjson.Created(w, out)
	return nil
}

func (h *handlers) updateAdjustment(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var a Adjustment
	if err := httpjson.Decode(r, &a); err != nil {
		return err
	}
	a.ID = id
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return SaveAdjustment(ctx, tx, &a) }); err != nil {
		return err
	}
	out, err := GetAdjustment(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) getAdjustment(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	a, err := GetAdjustment(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, a)
	return nil
}

type transferReq struct {
	Transfer
	// ReceiveNow receives the goods at once (on ReceivedDate, else Date).
	ReceiveNow *bool `json:"receive_now"`
}

func (h *handlers) createTransfer(w http.ResponseWriter, r *http.Request) error {
	var req transferReq
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	t := req.Transfer
	t.ID = uuid.Nil
	var recv time.Time
	if req.ReceiveNow == nil || *req.ReceiveNow {
		recv = t.Date.Time
		if !t.ReceivedDate.IsZero() {
			recv = t.ReceivedDate.Time
		}
	}
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return CreateTransfer(ctx, tx, &t, recv) }); err != nil {
		return err
	}
	out, err := GetTransfer(ctx, h.d.Pool, t.ID)
	if err != nil {
		return err
	}
	httpjson.Created(w, out)
	return nil
}

func (h *handlers) receiveTransfer(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		Date datex.Date `json:"date"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if req.Date.IsZero() {
		return httpjson.Invalid(map[string]string{"date": "required"})
	}
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return ReceiveTransfer(ctx, tx, id, req.Date.Time) }); err != nil {
		return err
	}
	out, err := GetTransfer(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) getTransfer(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	t, err := GetTransfer(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, t)
	return nil
}

func (h *handlers) saveCount(w http.ResponseWriter, r *http.Request, id uuid.UUID) error {
	var c Count
	if err := httpjson.Decode(r, &c); err != nil {
		return err
	}
	c.ID = id
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return SaveCount(ctx, tx, &c) }); err != nil {
		return err
	}
	out, err := GetCount(ctx, h.d.Pool, c.ID)
	if err != nil {
		return err
	}
	if id == uuid.Nil {
		httpjson.Created(w, out)
	} else {
		httpjson.OK(w, out)
	}
	return nil
}

func (h *handlers) createCount(w http.ResponseWriter, r *http.Request) error {
	return h.saveCount(w, r, uuid.Nil)
}

func (h *handlers) updateCount(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.saveCount(w, r, id)
}

func (h *handlers) postCount(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return PostCount(ctx, tx, id) }); err != nil {
		return err
	}
	out, err := GetCount(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) getCount(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	c, err := GetCount(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, c)
	return nil
}

// --- reports ---

// StockRow is stock on hand for an item in a warehouse.
type StockRow struct {
	ItemID        uuid.UUID `json:"item_id"`
	ItemCode      string    `json:"item_code"`
	ItemName      string    `json:"item_name"`
	WarehouseID   uuid.UUID `json:"warehouse_id"`
	WarehouseName string    `json:"warehouse_name"`
	Qty           money.D   `json:"qty"`
	Value         money.D   `json:"value"`
	AvgCost       money.D   `json:"avg_cost"`
	MinStock      money.D   `json:"min_stock"`
}

func optUUID(r *http.Request, key string) (*uuid.UUID, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{key: "invalid_id"})
	}
	return &id, nil
}

func (h *handlers) stockOnHand(w http.ResponseWriter, r *http.Request) error {
	item, err := optUUID(r, "item_id")
	if err != nil {
		return err
	}
	wh, err := optUUID(r, "warehouse_id")
	if err != nil {
		return err
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT i.id, i.code, i.name, w.id, w.name, s.qty, s.value, i.min_stock
		FROM stock_balances s JOIN items i ON i.id = s.item_id JOIN warehouses w ON w.id = s.warehouse_id
		WHERE s.business_id = $1 AND ($2::uuid IS NULL OR s.item_id = $2) AND ($3::uuid IS NULL OR s.warehouse_id = $3)
		  AND (s.qty <> 0 OR s.value <> 0 OR $2::uuid IS NOT NULL)
		ORDER BY lower(i.name), i.code, w.code`, tenancy.From(r.Context()).ID, item, wh)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []StockRow{}
	total := money.Zero
	for rows.Next() {
		var s StockRow
		if err := rows.Scan(&s.ItemID, &s.ItemCode, &s.ItemName, &s.WarehouseID, &s.WarehouseName, &s.Qty, &s.Value, &s.MinStock); err != nil {
			return err
		}
		s.AvgCost = money.Zero
		if s.Qty.IsPositive() {
			s.AvgCost = s.Value.DivRound(s.Qty, 4)
		}
		total = total.Add(s.Value)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if file, err := wantsFile(r); err != nil {
		return err
	} else if file {
		return export.Respond(w, r, stockReport(r, out, total))
	}
	httpjson.OK(w, map[string]any{"rows": out, "total_value": total})
	return nil
}

// CardLine is a stock card (kartu stok) row.
type CardLine struct {
	MoveID       uuid.UUID  `json:"move_id"`
	Date         datex.Date `json:"date"`
	WarehouseID  uuid.UUID  `json:"warehouse_id"`
	SourceType   string     `json:"source_type"`
	SourceID     uuid.UUID  `json:"source_id"`
	SourceNumber string     `json:"source_number"`
	QtyIn        money.D    `json:"qty_in"`
	QtyOut       money.D    `json:"qty_out"`
	UnitCost     money.D    `json:"unit_cost"`
	Value        money.D    `json:"value"` // signed
	BalanceQty   money.D    `json:"balance_qty"`
	BalanceValue money.D    `json:"balance_value"`
}

// StockCard returns the opening quantity and value before from and the
// moves in [from, to] with running totals, for one item in one warehouse or
// across all (warehouseID nil).
func StockCard(ctx context.Context, q dbx.Querier, itemID uuid.UUID, warehouseID *uuid.UUID, from, to time.Time) (openQty, openValue money.D, lines []CardLine, err error) {
	b := tenancy.From(ctx)
	if err = q.QueryRow(ctx, `
		SELECT COALESCE(sum(qty_in - qty_out), 0), COALESCE(sum(CASE WHEN qty_in > 0 THEN total_cost ELSE -total_cost END), 0) FROM stock_moves
		WHERE business_id = $1 AND item_id = $2 AND ($3::uuid IS NULL OR warehouse_id = $3) AND date < $4`, b.ID, itemID, warehouseID, from).
		Scan(&openQty, &openValue); err != nil {
		return
	}
	rows, err := q.Query(ctx, `
		SELECT id, date, warehouse_id, source_type, source_id, source_number, qty_in, qty_out, unit_cost,
		       CASE WHEN qty_in > 0 THEN total_cost ELSE -total_cost END
		FROM stock_moves WHERE business_id = $1 AND item_id = $2 AND ($3::uuid IS NULL OR warehouse_id = $3) AND date BETWEEN $4 AND $5
		ORDER BY date, seq`, b.ID, itemID, warehouseID, from, to)
	if err != nil {
		return
	}
	defer rows.Close()
	qty, val := openQty, openValue
	lines = []CardLine{}
	for rows.Next() {
		var l CardLine
		if err = rows.Scan(&l.MoveID, &l.Date.Time, &l.WarehouseID, &l.SourceType, &l.SourceID, &l.SourceNumber, &l.QtyIn, &l.QtyOut, &l.UnitCost, &l.Value); err != nil {
			return
		}
		qty = qty.Add(l.QtyIn).Sub(l.QtyOut)
		val = val.Add(l.Value)
		l.BalanceQty, l.BalanceValue = qty, val
		lines = append(lines, l)
	}
	err = rows.Err()
	return
}

func (h *handlers) stockCard(w http.ResponseWriter, r *http.Request) error {
	item, err := optUUID(r, "item_id")
	if err != nil {
		return err
	}
	if item == nil {
		return httpjson.Invalid(map[string]string{"item_id": "required"})
	}
	wh, err := optUUID(r, "warehouse_id")
	if err != nil {
		return err
	}
	from, to := ledger.DateRange(r)
	oq, ov, lines, err := StockCard(r.Context(), h.d.Pool, *item, wh, from, to)
	if err != nil {
		return err
	}
	cq, cv := oq, ov
	if n := len(lines); n > 0 {
		cq, cv = lines[n-1].BalanceQty, lines[n-1].BalanceValue
	}
	if file, err := wantsFile(r); err != nil {
		return err
	} else if file {
		var label string
		_ = h.d.Pool.QueryRow(r.Context(), `SELECT code || ' ' || name FROM items WHERE business_id = $1 AND id = $2`, tenancy.From(r.Context()).ID, *item).Scan(&label)
		return export.Respond(w, r, stockCardReport(r, label, from, to, oq, ov, cq, cv, lines))
	}
	httpjson.OK(w, map[string]any{"opening_qty": oq, "opening_value": ov, "closing_qty": cq, "closing_value": cv, "lines": lines})
	return nil
}

// LowStockRow is a stocked item at or under its minimum, across warehouses
// or (with ?by_warehouse=1) in one warehouse.
type LowStockRow struct {
	ItemID        uuid.UUID  `json:"item_id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	Qty           money.D    `json:"qty"`
	MinStock      money.D    `json:"min_stock"`
	WarehouseID   *uuid.UUID `json:"warehouse_id,omitempty"`
	WarehouseName string     `json:"warehouse_name,omitempty"`
}

func (h *handlers) lowStock(w http.ResponseWriter, r *http.Request) error {
	byWh := r.URL.Query().Get("by_warehouse")
	sql := `
		SELECT i.id, i.code, i.name, COALESCE(sum(s.qty), 0) AS qty, i.min_stock, NULL::uuid, ''::text
		FROM items i LEFT JOIN stock_balances s ON s.item_id = i.id AND s.business_id = i.business_id
		WHERE i.business_id = $1 AND i.track_stock AND NOT i.is_archived AND i.min_stock > 0
		GROUP BY i.id HAVING COALESCE(sum(s.qty), 0) <= i.min_stock
		ORDER BY lower(i.name)`
	if byWh == "1" || byWh == "true" {
		sql = `
		SELECT i.id, i.code, i.name, COALESCE(s.qty, 0), i.min_stock, w.id, w.name
		FROM items i CROSS JOIN warehouses w
		LEFT JOIN stock_balances s ON s.item_id = i.id AND s.warehouse_id = w.id AND s.business_id = i.business_id
		WHERE i.business_id = $1 AND w.business_id = $1 AND NOT w.is_archived
		  AND i.track_stock AND NOT i.is_archived AND i.min_stock > 0 AND COALESCE(s.qty, 0) <= i.min_stock
		ORDER BY lower(i.name), w.is_default DESC, w.code`
	}
	rows, err := h.d.Pool.Query(r.Context(), sql, tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []LowStockRow{}
	for rows.Next() {
		var l LowStockRow
		if err := rows.Scan(&l.ItemID, &l.Code, &l.Name, &l.Qty, &l.MinStock, &l.WarehouseID, &l.WarehouseName); err != nil {
			return err
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}
