package imports

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

// find looks a master up by code (exact) or name (case-insensitive) and
// caches it under kind. Archived rows left behind by an undone import are
// brought back so a re-import can use them.
func (x *executor) find(kind, table, ref string, extra string) (uuid.UUID, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return uuid.Nil, false
	}
	key := kind + ":" + strings.ToLower(ref)
	if id, ok := x.cache[key]; ok {
		return id, true
	}
	var id uuid.UUID
	var archived bool
	err := x.q.QueryRow(x.ctx, `SELECT id, is_archived FROM `+table+` WHERE business_id = $1 AND (code = $2 OR lower(name) = lower($2)`+extra+`)
		ORDER BY (code = $2) DESC, is_archived, created_at LIMIT 1`, x.biz.ID, ref).Scan(&id, &archived)
	if err != nil {
		return uuid.Nil, false
	}
	if archived {
		if !x.revive(table, kind, id) {
			return uuid.Nil, false
		}
	}
	x.put(key, id)
	return id, true
}

// revive unarchives a master that an undone import archived.
func (x *executor) revive(table, entity string, id uuid.UUID) bool {
	var undone bool
	_ = x.q.QueryRow(x.ctx, `SELECT EXISTS (SELECT 1 FROM import_records r JOIN imports i ON i.id = r.import_id
		WHERE r.business_id = $1 AND r.entity_id = $2 AND i.status = 'undone')`, x.biz.ID, id).Scan(&undone)
	if !undone {
		return false
	}
	if _, err := x.q.Exec(x.ctx, `UPDATE `+table+` SET is_archived = false WHERE business_id = $1 AND id = $2`, x.biz.ID, id); err != nil {
		return false
	}
	_ = audit.Record(x.ctx, x.q, audit.Entry{Action: "restore", Entity: entity, EntityID: id, Summary: "Dipulihkan oleh impor"})
	return true
}

func (x *executor) account(ref string) (uuid.UUID, bool) {
	return x.find("account", "accounts", ref, "")
}

func (x *executor) contact(ref string) (uuid.UUID, bool) {
	return x.find("contact", "contacts", ref, "")
}

func (x *executor) item(ref string) (uuid.UUID, bool) {
	return x.find("item", "items", ref, " OR (sku <> '' AND sku = $2)")
}

func (x *executor) warehouseFind(ref string) (uuid.UUID, bool) {
	return x.find("warehouse", "warehouses", ref, "")
}

// accountCategory returns an account's category.
func (x *executor) accountCategory(id uuid.UUID) string {
	var c string
	_ = x.q.QueryRow(x.ctx, `SELECT category FROM accounts WHERE business_id = $1 AND id = $2`, x.biz.ID, id).Scan(&c)
	return c
}

var nonCode = regexp.MustCompile(`[^A-Za-z0-9]+`)

func codeOf(name string, max int) string {
	c := strings.ToUpper(strings.Trim(nonCode.ReplaceAllString(name, "-"), "-"))
	if len(c) > max {
		c = c[:max]
	}
	if c == "" {
		c = "X"
	}
	return c
}

// unit finds or creates a unit of measure by code or name.
func (x *executor) unit(name string) (uuid.UUID, error) {
	if id, ok := x.find("unit", "units", name, ""); ok {
		return id, nil
	}
	u, err := sqlc.New(x.q).InsertUnit(x.ctx, sqlc.InsertUnitParams{BusinessID: x.biz.ID, Code: codeOf(name, 20), Name: strings.TrimSpace(name)})
	if err != nil {
		return uuid.Nil, err
	}
	if err := x.created("unit", "unit:"+strings.ToLower(name), u.ID, u.Code+" "+u.Name); err != nil {
		return uuid.Nil, err
	}
	x.put("unit:"+strings.ToLower(strings.TrimSpace(name)), u.ID)
	return u.ID, nil
}

// itemCategory finds or creates an item category by name.
func (x *executor) itemCategory(name string) (uuid.UUID, error) {
	key := "item_category:" + strings.ToLower(strings.TrimSpace(name))
	if id, ok := x.cache[key]; ok {
		return id, nil
	}
	var id uuid.UUID
	if err := x.q.QueryRow(x.ctx, `SELECT id FROM item_categories WHERE business_id = $1 AND lower(name) = lower($2) ORDER BY is_archived LIMIT 1`, x.biz.ID, strings.TrimSpace(name)).Scan(&id); err == nil {
		x.put(key, id)
		return id, nil
	}
	c, err := sqlc.New(x.q).InsertItemCategory(x.ctx, sqlc.InsertItemCategoryParams{BusinessID: x.biz.ID, Name: strings.TrimSpace(name)})
	if err != nil {
		return uuid.Nil, err
	}
	if err := x.created("item_category", key, c.ID, c.Name); err != nil {
		return uuid.Nil, err
	}
	x.put(key, c.ID)
	return c.ID, nil
}

// assetCategory finds or creates an asset category by name.
func (x *executor) assetCategory(name string) (uuid.UUID, error) {
	key := "asset_category:" + strings.ToLower(strings.TrimSpace(name))
	if id, ok := x.cache[key]; ok {
		return id, nil
	}
	var id uuid.UUID
	if err := x.q.QueryRow(x.ctx, `SELECT id FROM asset_categories WHERE business_id = $1 AND lower(name) = lower($2) ORDER BY is_archived LIMIT 1`, x.biz.ID, strings.TrimSpace(name)).Scan(&id); err == nil {
		x.put(key, id)
		return id, nil
	}
	if err := x.q.QueryRow(x.ctx, `INSERT INTO asset_categories (business_id, name) VALUES ($1, $2) RETURNING id`, x.biz.ID, strings.TrimSpace(name)).Scan(&id); err != nil {
		return uuid.Nil, err
	}
	if err := x.created("asset_category", key, id, name); err != nil {
		return uuid.Nil, err
	}
	x.put(key, id)
	return id, nil
}

// warehouse finds or creates a warehouse by code or name; empty is the
// default warehouse.
func (x *executor) warehouse(name string) (uuid.UUID, error) {
	if strings.TrimSpace(name) == "" {
		if id, ok := x.cache["warehouse:"]; ok {
			return id, nil
		}
		var id uuid.UUID
		err := x.q.QueryRow(x.ctx, `SELECT id FROM warehouses WHERE business_id = $1 AND NOT is_archived ORDER BY is_default DESC, created_at LIMIT 1`, x.biz.ID).Scan(&id)
		if err != nil {
			if !dbx.IsNoRows(err) {
				return uuid.Nil, err
			}
			name = "Gudang Utama"
		} else {
			x.put("warehouse:", id)
			return id, nil
		}
	}
	if id, ok := x.warehouseFind(name); ok {
		return id, nil
	}
	var n int
	_ = x.q.QueryRow(x.ctx, `SELECT count(*) FROM warehouses WHERE business_id = $1`, x.biz.ID).Scan(&n)
	w, err := sqlc.New(x.q).InsertWarehouse(x.ctx, sqlc.InsertWarehouseParams{BusinessID: x.biz.ID, Code: fmt.Sprintf("WH%02d", n+1), Name: strings.TrimSpace(name), IsDefault: n == 0})
	if err != nil {
		return uuid.Nil, err
	}
	if err := x.created("warehouse", "warehouse:"+strings.ToLower(name), w.ID, w.Code+" "+w.Name); err != nil {
		return uuid.Nil, err
	}
	x.put("warehouse:"+strings.ToLower(strings.TrimSpace(name)), w.ID)
	return w.ID, nil
}

// created records an auto-created master in the audit trail and the import.
func (x *executor) created(entity, key string, id uuid.UUID, summary string) error {
	if err := audit.Record(x.ctx, x.q, audit.Entry{Action: "create", Entity: entity, EntityID: id, Summary: summary}); err != nil {
		return err
	}
	return x.record(entity, key, id)
}

// tax returns a tax by code.
func (x *executor) tax(code string) (uuid.UUID, bool) {
	key := "tax:" + code
	if id, ok := x.cache[key]; ok {
		return id, true
	}
	var id uuid.UUID
	if err := x.q.QueryRow(x.ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2 LIMIT 1`, x.biz.ID, code).Scan(&id); err != nil {
		return uuid.Nil, false
	}
	x.put(key, id)
	return id, true
}

// ppnFor is the standard output/input VAT in force on d: PPN 12% (with the
// 11/12 other base) from 2025, 11% from April 2022.
func (x *executor) ppnFor(d time.Time) (uuid.UUID, bool) {
	code := "PPN12"
	if d.Before(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)) {
		code = "PPN11"
	}
	return x.tax(code)
}

// salesInvoice finds an invoice by the number it had in the source file (as
// imported) or its number or reference here.
func (x *executor) salesInvoice(ref string) (uuid.UUID, bool) {
	if id, ok := x.done("sales_invoice", strings.ToLower(ref)); ok {
		return id, true
	}
	var id uuid.UUID
	err := x.q.QueryRow(x.ctx, `SELECT id FROM sales_invoices WHERE business_id = $1 AND state <> 'void' AND (number = $2 OR reference = $2 OR reference LIKE $3)
		ORDER BY (number = $2) DESC, created_at LIMIT 1`, x.biz.ID, ref, likeEscape(ref)+" %").Scan(&id)
	return id, err == nil
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// purchaseBill finds a bill by its number in the source file, its number
// here or the supplier's invoice number.
func (x *executor) purchaseBill(ref string, supplier uuid.UUID) (uuid.UUID, bool) {
	if id, ok := x.done("purchase_bill", strings.ToLower(ref)); ok {
		return id, true
	}
	var id uuid.UUID
	err := x.q.QueryRow(x.ctx, `SELECT id FROM purchase_bills WHERE business_id = $1 AND status <> 'void' AND (number = $2 OR supplier_invoice_number = $2)
		ORDER BY (supplier_id = $3) DESC, (number = $2) DESC, created_at LIMIT 1`, x.biz.ID, ref, supplier).Scan(&id)
	return id, err == nil
}
