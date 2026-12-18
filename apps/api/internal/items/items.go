// Package items is the product and service master (PRO-2003, PRO-1996):
// units, categories and items with their default taxes, Coretax goods or
// service code, account overrides and costing method.
//
// Coretax reference codes: an item carries the 6-digit DJP goods/service code
// (kode barang/jasa) that every Coretax e-Faktur XML line needs. Codes are
// validated against DJP's official reference list shipped in internal/coretax
// (see its SOURCES.md); GET /items/coretax-codes searches it for the item form.
package items

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/coretax"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Item types.
const (
	TypeInventory    = "inventory"
	TypeNonInventory = "non_inventory"
	TypeService      = "service"
)

// DefaultUnits are seeded for every business, each with its DJP unit code
// for the Coretax e-Faktur XML (coretax.Units).
var DefaultUnits = []struct{ Code, Name, CoretaxCode string }{
	{"PCS", "Pcs", coretax.UnitPiece}, {"UNIT", "Unit", coretax.UnitUnit}, {"BOX", "Box", coretax.UnitBox},
	{"PAK", "Pak", coretax.UnitOther}, {"LUSIN", "Lusin", "UM.0017"},
	{"KG", "Kilogram", coretax.UnitKilogram}, {"GR", "Gram", "UM.0004"}, {"LTR", "Liter", coretax.UnitLiter},
	{"M", "Meter", coretax.UnitMeter}, {"JAM", "Jam", coretax.UnitHour}, {"BLN", "Bulan", coretax.UnitMonth},
}

// Seed creates the default units. ctx need not carry a business.
func Seed(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	qs := sqlc.New(q)
	for _, u := range DefaultUnits {
		code := u.CoretaxCode
		if _, err := qs.InsertUnit(ctx, sqlc.InsertUnitParams{BusinessID: businessID, Code: u.Code, Name: u.Name, CoretaxUnitCode: &code}); err != nil {
			return fmt.Errorf("items.Seed %s: %w", u.Code, err)
		}
	}
	return nil
}

// Get returns an item of the business in ctx, or httpjson.ErrNotFound.
func Get(ctx context.Context, q dbx.Querier, id uuid.UUID) (sqlc.Item, error) {
	it, err := sqlc.New(q).GetItem(ctx, sqlc.GetItemParams{BusinessID: tenancy.From(ctx).ID, ID: id})
	if dbx.IsNoRows(err) {
		return it, httpjson.ErrNotFound
	}
	return it, err
}

// IsStocked reports whether stock moves are tracked for it.
func IsStocked(it sqlc.Item) bool { return it.Type == TypeInventory && it.TrackStock }

func pick(ctx context.Context, q dbx.Querier, override *uuid.UUID, key string) (uuid.UUID, error) {
	if override != nil {
		return *override, nil
	}
	return ledger.Mapped(ctx, q, key)
}

// IncomeAccount is the revenue account for selling it: the item's own, else
// service_revenue for services, else sales_revenue.
func IncomeAccount(ctx context.Context, q dbx.Querier, it sqlc.Item) (uuid.UUID, error) {
	key := "sales_revenue"
	if it.Type == TypeService {
		key = "service_revenue"
	}
	return pick(ctx, q, it.IncomeAccountID, key)
}

// ExpenseAccount is the debit account when buying a non-stocked item: the
// item's own, else expense_default.
func ExpenseAccount(ctx context.Context, q dbx.Querier, it sqlc.Item) (uuid.UUID, error) {
	return pick(ctx, q, it.ExpenseAccountID, "expense_default")
}

// InventoryAccount is the item's inventory account, else the inventory mapping.
func InventoryAccount(ctx context.Context, q dbx.Querier, it sqlc.Item) (uuid.UUID, error) {
	return pick(ctx, q, it.InventoryAccountID, "inventory")
}

// COGSAccount is the item's cost of goods sold account, else the cogs mapping.
func COGSAccount(ctx context.Context, q dbx.Querier, it sqlc.Item) (uuid.UUID, error) {
	return pick(ctx, q, it.CogsAccountID, "cogs")
}

// ToBaseQty converts qty in unitID to the item's base unit. A nil unit or the
// base unit itself returns qty unchanged.
func ToBaseQty(ctx context.Context, q dbx.Querier, it sqlc.Item, unitID *uuid.UUID, qty money.D) (money.D, error) {
	if unitID == nil || (it.UnitID != nil && *unitID == *it.UnitID) {
		return qty, nil
	}
	var factor money.D
	err := q.QueryRow(ctx, `SELECT factor FROM item_units WHERE item_id = $1 AND unit_id = $2`, it.ID, *unitID).Scan(&factor)
	if dbx.IsNoRows(err) {
		return qty, httpjson.Invalid(map[string]string{"unit_id": "unit_not_on_item"})
	}
	if err != nil {
		return qty, err
	}
	return qty.Mul(factor).Round(4), nil
}
