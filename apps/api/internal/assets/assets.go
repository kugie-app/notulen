// Package assets is the fixed asset register (PRO-1999): asset categories,
// assets with a commercial and a fiscal depreciation book, the monthly
// depreciation run, disposal, and the register and fiscal correction reports.
//
// The commercial book posts to the ledger (source_type "depreciation", one
// entry per asset per month). The fiscal book follows UU PPh pasal 11 and
// PMK 72/2023 and is computed only, for the koreksi fiskal report.
package assets

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Journal source types posted by this module.
const (
	SourceAcquisition  = "fixed_asset"
	SourceDepreciation = "depreciation"
	SourceDisposal     = "asset_disposal"
)

// Asset statuses.
const (
	StatusActive           = "active"
	StatusDisposed         = "disposed"
	StatusFullyDepreciated = "fully_depreciated"
)

func init() {
	app.OnBusinessCreated("asset_categories", SeedCategories)
	app.Register(app.Module{Name: "assets", Mount: Mount})
	app.SyncTable("fixed_assets", "asset_categories")
	shapes.TableModule["fixed_assets"] = tenancy.ModAssets
	shapes.TableModule["asset_categories"] = tenancy.ModAssets
}

// SeedCategory is a default asset category. Account codes refer to the
// default chart in ledger/seed.go; "" falls back to the account mapping.
type SeedCategory struct {
	Name, AssetCode, AccumCode, ExpenseCode string
	Method                                  string
	LifeMonths                              int32
	FiscalGroup, FiscalMethod               string
}

// DefaultCategories are seeded for every new business.
var DefaultCategories = []SeedCategory{
	{"Tanah", "1-2001", "", "", NoDepreciation, 0, "tanah", StraightLine},
	{"Bangunan", "1-2002", "1-2102", "", StraightLine, 240, "bangunan_permanen", StraightLine},
	{"Kendaraan", "1-2003", "1-2103", "", StraightLine, 96, "kelompok_2", StraightLine},
	{"Peralatan Kantor", "1-2004", "1-2104", "", StraightLine, 48, "kelompok_1", StraightLine},
	{"Mesin", "1-2005", "1-2105", "", StraightLine, 96, "kelompok_2", StraightLine},
	{"Komputer", "", "", "", StraightLine, 48, "kelompok_1", StraightLine},
}

// SeedCategories creates the default asset categories. ctx need not carry a
// business. Codes missing from the chart are left null (mapping fallback).
func SeedCategories(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	qs := sqlc.New(q)
	code := func(c string) *uuid.UUID {
		if c == "" {
			return nil
		}
		a, err := qs.GetAccountByCode(ctx, sqlc.GetAccountByCodeParams{BusinessID: businessID, Code: c})
		if err != nil {
			return nil
		}
		return &a.ID
	}
	for _, c := range DefaultCategories {
		if _, err := qs.InsertAssetCategory(ctx, sqlc.InsertAssetCategoryParams{
			BusinessID: businessID, Name: c.Name, AssetAccountID: code(c.AssetCode), AccumulatedAccountID: code(c.AccumCode),
			ExpenseAccountID: code(c.ExpenseCode), Method: c.Method, UsefulLifeMonths: c.LifeMonths,
			FiscalGroup: c.FiscalGroup, FiscalMethod: c.FiscalMethod,
		}); err != nil {
			return fmt.Errorf("assets.SeedCategories %s: %w", c.Name, err)
		}
	}
	return nil
}

// fiscalYearStart returns the business's first month of the tax year.
func fiscalYearStart(ctx context.Context, q dbx.Querier, businessID uuid.UUID) (int, error) {
	var fys int
	err := q.QueryRow(ctx, `SELECT fiscal_year_start FROM businesses WHERE id = $1`, businessID).Scan(&fys)
	return fys, err
}

// CommercialPlanFor builds the commercial plan of a stored asset.
func CommercialPlanFor(a sqlc.FixedAsset) Plan {
	p := CommercialPlan(a.Method, a.Cost, a.ResidualValue, MonthOf(a.DepreciationStart), int(a.UsefulLifeMonths), a.SwitchToStraightLine)
	if a.OpeningAsOf != nil {
		m := MonthOf(*a.OpeningAsOf)
		p.OpeningThrough, p.OpeningAccum = &m, a.OpeningAccumulated
	}
	if a.DisposalDate != nil {
		m := MonthOf(*a.DisposalDate)
		p.Stop = &m
	}
	return p
}

// FiscalPlanFor builds the fiscal plan of a stored asset. Fiscal depreciation
// starts in the month of acquisition (UU PPh pasal 11 ayat (3)).
func FiscalPlanFor(a sqlc.FixedAsset, fyStart int) Plan {
	p := FiscalPlan(a.FiscalGroup, a.FiscalMethod, a.Cost, MonthOf(a.AcquisitionDate), fyStart)
	if a.OpeningAsOf != nil {
		m := MonthOf(*a.OpeningAsOf)
		p.OpeningThrough, p.OpeningAccum = &m, a.OpeningFiscalAccumulated
	}
	if a.DisposalDate != nil {
		m := MonthOf(*a.DisposalDate)
		p.Stop = &m
	}
	return p
}

// AssetInput creates or patches an asset. On create, nil fields take the
// category default, then the account mapping. On update, nil fields keep the
// stored value.
type AssetInput struct {
	Name                     *string          `json:"name"`
	CategoryID               *uuid.UUID       `json:"category_id"`
	AcquisitionDate          *datex.Date      `json:"acquisition_date"`
	Cost                     *decimal.Decimal `json:"cost"`
	ResidualValue            *decimal.Decimal `json:"residual_value"`
	Quantity                 *decimal.Decimal `json:"quantity"`
	Location                 *string          `json:"location"`
	ContactID                *uuid.UUID       `json:"contact_id"`
	Description              *string          `json:"description"`
	DepreciationStart        *datex.Date      `json:"depreciation_start"`
	AssetAccountID           *uuid.UUID       `json:"asset_account_id"`
	AccumulatedAccountID     *uuid.UUID       `json:"accumulated_account_id"`
	ExpenseAccountID         *uuid.UUID       `json:"expense_account_id"`
	Method                   *string          `json:"method"`
	UsefulLifeMonths         *int32           `json:"useful_life_months"`
	SwitchToStraightLine     *bool            `json:"switch_to_straight_line"`
	FiscalGroup              *string          `json:"fiscal_group"`
	FiscalMethod             *string          `json:"fiscal_method"`
	AcquisitionMode          *string          `json:"acquisition_mode"` // paid_elsewhere | credit
	CreditAccountID          *uuid.UUID       `json:"credit_account_id"`
	OpeningAsOf              *datex.Date      `json:"opening_as_of"`
	OpeningAccumulated       *decimal.Decimal `json:"opening_accumulated"`
	OpeningFiscalAccumulated *decimal.Decimal `json:"opening_fiscal_accumulated"`
}

// financial reports whether in touches a field that affects the books.
func (in AssetInput) financial(a sqlc.FixedAsset) bool {
	ne := func(p *decimal.Decimal, v decimal.Decimal) bool { return p != nil && !p.Equal(v) }
	nd := func(p *datex.Date, v time.Time) bool { return p != nil && !p.Equal(v) }
	nu := func(p *uuid.UUID, v uuid.UUID) bool { return p != nil && *p != v }
	nup := func(p *uuid.UUID, v *uuid.UUID) bool { return p != nil && (v == nil || *p != *v) }
	ns := func(p *string, v string) bool { return p != nil && *p != v }
	return nd(in.AcquisitionDate, a.AcquisitionDate) || ne(in.Cost, a.Cost) || ne(in.ResidualValue, a.ResidualValue) ||
		nd(in.DepreciationStart, a.DepreciationStart) || nu(in.AssetAccountID, a.AssetAccountID) ||
		nu(in.AccumulatedAccountID, a.AccumulatedAccountID) || nu(in.ExpenseAccountID, a.ExpenseAccountID) ||
		ns(in.Method, a.Method) || (in.UsefulLifeMonths != nil && *in.UsefulLifeMonths != a.UsefulLifeMonths) ||
		(in.SwitchToStraightLine != nil && *in.SwitchToStraightLine != a.SwitchToStraightLine) ||
		ns(in.FiscalGroup, a.FiscalGroup) || ns(in.FiscalMethod, a.FiscalMethod) || ns(in.AcquisitionMode, a.AcquisitionMode) ||
		nup(in.CreditAccountID, a.CreditAccountID) || ne(in.OpeningAccumulated, a.OpeningAccumulated) ||
		ne(in.OpeningFiscalAccumulated, a.OpeningFiscalAccumulated) ||
		(in.OpeningAsOf != nil && (in.OpeningAsOf.IsZero() != (a.OpeningAsOf == nil) || (a.OpeningAsOf != nil && !in.OpeningAsOf.Equal(*a.OpeningAsOf))))
}

// apply overlays in onto a (the stored asset, or a blank one on create).
func (in AssetInput) apply(a *sqlc.FixedAsset) {
	if in.Name != nil {
		a.Name = strings.TrimSpace(*in.Name)
	}
	if in.CategoryID != nil {
		a.CategoryID = in.CategoryID
	}
	if in.AcquisitionDate != nil {
		a.AcquisitionDate = in.AcquisitionDate.Time
	}
	if in.Cost != nil {
		a.Cost = money.Round2(*in.Cost)
	}
	if in.ResidualValue != nil {
		a.ResidualValue = money.Round2(*in.ResidualValue)
	}
	if in.Quantity != nil {
		a.Quantity = *in.Quantity
	}
	if in.Location != nil {
		a.Location = *in.Location
	}
	if in.ContactID != nil {
		a.ContactID = in.ContactID
		if *in.ContactID == uuid.Nil {
			a.ContactID = nil
		}
	}
	if in.Description != nil {
		a.Description = *in.Description
	}
	if in.DepreciationStart != nil {
		a.DepreciationStart = in.DepreciationStart.Time
	}
	if in.AssetAccountID != nil {
		a.AssetAccountID = *in.AssetAccountID
	}
	if in.AccumulatedAccountID != nil {
		a.AccumulatedAccountID = *in.AccumulatedAccountID
	}
	if in.ExpenseAccountID != nil {
		a.ExpenseAccountID = *in.ExpenseAccountID
	}
	if in.Method != nil {
		a.Method = *in.Method
	}
	if in.UsefulLifeMonths != nil {
		a.UsefulLifeMonths = *in.UsefulLifeMonths
	}
	if in.SwitchToStraightLine != nil {
		a.SwitchToStraightLine = *in.SwitchToStraightLine
	}
	if in.FiscalGroup != nil {
		a.FiscalGroup = *in.FiscalGroup
	}
	if in.FiscalMethod != nil {
		a.FiscalMethod = *in.FiscalMethod
	}
	if in.AcquisitionMode != nil {
		a.AcquisitionMode = *in.AcquisitionMode
	}
	if in.CreditAccountID != nil {
		a.CreditAccountID = in.CreditAccountID
		if *in.CreditAccountID == uuid.Nil {
			a.CreditAccountID = nil
		}
	}
	if in.OpeningAsOf != nil {
		a.OpeningAsOf = in.OpeningAsOf.Ptr()
	}
	if in.OpeningAccumulated != nil {
		a.OpeningAccumulated = money.Round2(*in.OpeningAccumulated)
	}
	if in.OpeningFiscalAccumulated != nil {
		a.OpeningFiscalAccumulated = money.Round2(*in.OpeningFiscalAccumulated)
	}
}

// fillDefaults fills a new asset's unset fields from its category and the
// account mapping.
func fillDefaults(ctx context.Context, q dbx.Querier, in AssetInput, a *sqlc.FixedAsset) error {
	b := tenancy.From(ctx)
	var cat *sqlc.AssetCategory
	if a.CategoryID != nil {
		c, err := sqlc.New(q).GetAssetCategory(ctx, sqlc.GetAssetCategoryParams{BusinessID: b.ID, ID: *a.CategoryID})
		if err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.Invalid(map[string]string{"category_id": "not_found"})
			}
			return err
		}
		cat = &c
	}
	account := func(set *uuid.UUID, fromCat *uuid.UUID, key string, dst *uuid.UUID) error {
		if set != nil {
			return nil
		}
		if fromCat != nil {
			*dst = *fromCat
			return nil
		}
		id, err := ledger.Mapped(ctx, q, key)
		if err != nil {
			return err
		}
		*dst = id
		return nil
	}
	var ca, cacc, cexp *uuid.UUID
	if cat != nil {
		ca, cacc, cexp = cat.AssetAccountID, cat.AccumulatedAccountID, cat.ExpenseAccountID
	}
	if err := account(in.AssetAccountID, ca, "fixed_asset_default", &a.AssetAccountID); err != nil {
		return err
	}
	if err := account(in.AccumulatedAccountID, cacc, "accumulated_depreciation_default", &a.AccumulatedAccountID); err != nil {
		return err
	}
	if err := account(in.ExpenseAccountID, cexp, "depreciation_expense_default", &a.ExpenseAccountID); err != nil {
		return err
	}
	if in.Method == nil {
		a.Method = StraightLine
		if cat != nil {
			a.Method = cat.Method
		}
	}
	if in.UsefulLifeMonths == nil && cat != nil {
		a.UsefulLifeMonths = cat.UsefulLifeMonths
	}
	if in.FiscalGroup == nil {
		a.FiscalGroup = "kelompok_1"
		if cat != nil {
			a.FiscalGroup = cat.FiscalGroup
		}
	}
	if in.FiscalMethod == nil {
		a.FiscalMethod = StraightLine
		if cat != nil {
			a.FiscalMethod = cat.FiscalMethod
		}
	}
	if in.SwitchToStraightLine == nil {
		a.SwitchToStraightLine = true
	}
	if in.AcquisitionMode == nil {
		a.AcquisitionMode = "paid_elsewhere"
	}
	if in.DepreciationStart == nil {
		a.DepreciationStart = a.AcquisitionDate
	}
	if in.Quantity == nil || a.Quantity.IsZero() {
		a.Quantity = decimal.NewFromInt(1)
	}
	return nil
}

func validate(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset) error {
	f := map[string]string{}
	if a.Name == "" {
		f["name"] = "required"
	}
	if a.AcquisitionDate.IsZero() {
		f["acquisition_date"] = "required"
	}
	if !a.Cost.IsPositive() {
		f["cost"] = "must_be_positive"
	}
	if a.ResidualValue.IsNegative() || a.ResidualValue.GreaterThan(a.Cost) {
		f["residual_value"] = "invalid_residual"
	}
	if !a.Quantity.IsPositive() {
		f["quantity"] = "must_be_positive"
	}
	switch a.Method {
	case StraightLine, DecliningBalance:
		if a.UsefulLifeMonths <= 0 {
			f["useful_life_months"] = "required"
		}
	case NoDepreciation:
	default:
		f["method"] = "invalid_method"
	}
	if !a.DepreciationStart.IsZero() && !a.AcquisitionDate.IsZero() && a.DepreciationStart.Before(MonthOf(a.AcquisitionDate).Time) {
		f["depreciation_start"] = "before_acquisition"
	}
	g, ok := Fiscal(a.FiscalGroup)
	if !ok {
		f["fiscal_group"] = "invalid_fiscal_group"
	}
	switch a.FiscalMethod {
	case StraightLine:
	case DecliningBalance:
		// Buildings may only use garis lurus (UU PPh pasal 11 ayat (1)).
		if ok && (g.Building || !g.Depreciable) {
			f["fiscal_method"] = "straight_line_only"
		}
	default:
		f["fiscal_method"] = "invalid_method"
	}
	switch a.AcquisitionMode {
	case "paid_elsewhere":
	case "credit":
		if a.CreditAccountID == nil {
			f["credit_account_id"] = "required"
		}
	default:
		f["acquisition_mode"] = "invalid_mode"
	}
	if a.OpeningAccumulated.IsNegative() || a.OpeningAccumulated.GreaterThan(a.Cost.Sub(a.ResidualValue)) {
		f["opening_accumulated"] = "invalid_amount"
	}
	if a.OpeningFiscalAccumulated.IsNegative() || a.OpeningFiscalAccumulated.GreaterThan(a.Cost) {
		f["opening_fiscal_accumulated"] = "invalid_amount"
	}
	if (a.OpeningAccumulated.IsPositive() || a.OpeningFiscalAccumulated.IsPositive()) && a.OpeningAsOf == nil {
		f["opening_as_of"] = "required"
	}
	if a.OpeningAsOf != nil && a.OpeningAsOf.Before(a.AcquisitionDate) {
		f["opening_as_of"] = "before_acquisition"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	check := func(field string, id *uuid.UUID) {
		if id == nil {
			return
		}
		acc, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: *id})
		if err != nil {
			f[field] = "not_found"
		} else if acc.IsHeader || acc.IsArchived {
			f[field] = "header_or_archived"
		}
	}
	check("asset_account_id", &a.AssetAccountID)
	check("accumulated_account_id", &a.AccumulatedAccountID)
	check("expense_account_id", &a.ExpenseAccountID)
	check("credit_account_id", a.CreditAccountID)
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

// acquisitionDate is the date the acquisition entry is posted: the opening
// date for an existing asset, otherwise the acquisition date.
func acquisitionDate(a sqlc.FixedAsset) time.Time {
	if a.OpeningAsOf != nil {
		return *a.OpeningAsOf
	}
	return a.AcquisitionDate
}

// postAcquisition (re)posts Dr asset / Cr accumulated (opening) / Cr credit
// account, or removes the entry when the asset was paid elsewhere.
func postAcquisition(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset) error {
	if a.AcquisitionMode != "credit" || a.CreditAccountID == nil {
		return ledger.ReverseSource(ctx, q, SourceAcquisition, a.ID)
	}
	desc := "Perolehan " + a.Name
	lines := []ledger.Line{ledger.Dr(a.AssetAccountID, a.Cost, desc)}
	if a.OpeningAccumulated.IsPositive() {
		lines = append(lines, ledger.Cr(a.AccumulatedAccountID, a.OpeningAccumulated, "Akumulasi penyusutan awal "+a.Name))
	}
	lines = append(lines, ledger.Cr(*a.CreditAccountID, a.Cost.Sub(a.OpeningAccumulated), desc).WithContact(a.ContactID))
	_, err := ledger.Repost(ctx, q, ledger.Entry{
		Date: acquisitionDate(a), SourceType: SourceAcquisition, SourceID: &a.ID, SourceNumber: a.Number,
		Memo: desc, Lines: lines,
	})
	return err
}

func insertParams(a sqlc.FixedAsset) sqlc.InsertFixedAssetParams {
	return sqlc.InsertFixedAssetParams{
		BusinessID: a.BusinessID, Number: a.Number, Name: a.Name, CategoryID: a.CategoryID, AcquisitionDate: a.AcquisitionDate,
		Cost: a.Cost, ResidualValue: a.ResidualValue, Quantity: a.Quantity, Location: a.Location, ContactID: a.ContactID,
		Description: a.Description, DepreciationStart: a.DepreciationStart, AssetAccountID: a.AssetAccountID,
		AccumulatedAccountID: a.AccumulatedAccountID, ExpenseAccountID: a.ExpenseAccountID, Method: a.Method,
		UsefulLifeMonths: a.UsefulLifeMonths, SwitchToStraightLine: a.SwitchToStraightLine, FiscalGroup: a.FiscalGroup,
		FiscalMethod: a.FiscalMethod, AcquisitionMode: a.AcquisitionMode, CreditAccountID: a.CreditAccountID,
		OpeningAsOf: a.OpeningAsOf, OpeningAccumulated: a.OpeningAccumulated, OpeningFiscalAccumulated: a.OpeningFiscalAccumulated,
	}
}

// CreateAsset registers an asset and posts its acquisition entry when the
// mode is "credit". Other modules (e.g. a purchase bill line marked as a
// fixed asset) call it with acquisition_mode "paid_elsewhere".
func CreateAsset(ctx context.Context, q dbx.Querier, in AssetInput) (sqlc.FixedAsset, error) {
	b := tenancy.From(ctx)
	a := sqlc.FixedAsset{BusinessID: b.ID, Quantity: decimal.NewFromInt(1)}
	in.apply(&a)
	if a.AcquisitionDate.IsZero() {
		return a, httpjson.Invalid(map[string]string{"acquisition_date": "required"})
	}
	if err := fillDefaults(ctx, q, in, &a); err != nil {
		return a, err
	}
	if err := validate(ctx, q, a); err != nil {
		return a, err
	}
	if a.AcquisitionMode == "credit" {
		if err := tenancy.CheckLockDate(ctx, acquisitionDate(a)); err != nil {
			return a, err
		}
	}
	number, err := numbering.Next(ctx, q, b.ID, "fixed_asset", a.AcquisitionDate)
	if err != nil {
		return a, err
	}
	a.Number = number
	a, err = sqlc.New(q).InsertFixedAsset(ctx, insertParams(a))
	if err != nil {
		return a, err
	}
	if err := postAcquisition(ctx, q, a); err != nil {
		return a, err
	}
	return a, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "fixed_asset", EntityID: a.ID,
		Summary: a.Number + " " + a.Name + " Rp" + a.Cost.StringFixed(0)})
}

// UpdateAsset patches an asset. Once depreciation is posted (or the asset is
// disposed) only non-financial fields may change; reset the depreciation
// first to change cost, dates, accounts or methods.
func UpdateAsset(ctx context.Context, q dbx.Querier, id uuid.UUID, in AssetInput) (sqlc.FixedAsset, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	cur, err := qs.GetFixedAssetForUpdate(ctx, sqlc.GetFixedAssetForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return cur, httpjson.ErrNotFound
		}
		return cur, err
	}
	if in.CategoryID != nil {
		if _, err := qs.GetAssetCategory(ctx, sqlc.GetAssetCategoryParams{BusinessID: b.ID, ID: *in.CategoryID}); err != nil {
			return cur, httpjson.Invalid(map[string]string{"category_id": "not_found"})
		}
	}
	fin := in.financial(cur)
	if fin {
		if cur.Status == StatusDisposed {
			return cur, httpjson.Conflict("asset_disposed", "undo the disposal before changing the asset's figures")
		}
		n, err := qs.CountLiveDepreciations(ctx, sqlc.CountLiveDepreciationsParams{BusinessID: b.ID, AssetID: id})
		if err != nil {
			return cur, err
		}
		if n > 0 {
			return cur, httpjson.Conflict("depreciation_posted", "depreciation has been posted for this asset; reset it before changing cost, dates, accounts or methods")
		}
	}
	next := cur
	in.apply(&next)
	if err := validate(ctx, q, next); err != nil {
		return cur, err
	}
	if fin {
		if cur.AcquisitionMode == "credit" {
			if err := tenancy.CheckLockDate(ctx, acquisitionDate(cur)); err != nil {
				return cur, err
			}
		}
		if next.AcquisitionMode == "credit" {
			if err := tenancy.CheckLockDate(ctx, acquisitionDate(next)); err != nil {
				return cur, err
			}
		}
	}
	p := insertParams(next)
	out, err := qs.UpdateFixedAsset(ctx, sqlc.UpdateFixedAssetParams{
		BusinessID: b.ID, ID: id, Name: p.Name, CategoryID: p.CategoryID, AcquisitionDate: p.AcquisitionDate, Cost: p.Cost,
		ResidualValue: p.ResidualValue, Quantity: p.Quantity, Location: p.Location, ContactID: p.ContactID,
		Description: p.Description, DepreciationStart: p.DepreciationStart, AssetAccountID: p.AssetAccountID,
		AccumulatedAccountID: p.AccumulatedAccountID, ExpenseAccountID: p.ExpenseAccountID, Method: p.Method,
		UsefulLifeMonths: p.UsefulLifeMonths, SwitchToStraightLine: p.SwitchToStraightLine, FiscalGroup: p.FiscalGroup,
		FiscalMethod: p.FiscalMethod, AcquisitionMode: p.AcquisitionMode, CreditAccountID: p.CreditAccountID,
		OpeningAsOf: p.OpeningAsOf, OpeningAccumulated: p.OpeningAccumulated, OpeningFiscalAccumulated: p.OpeningFiscalAccumulated,
	})
	if err != nil {
		return cur, err
	}
	if fin {
		if err := postAcquisition(ctx, q, out); err != nil {
			return cur, err
		}
		// A new life or method may finish (or reopen) the schedule.
		if err := refreshStatus(ctx, q, out); err != nil {
			return cur, err
		}
		if out, err = qs.GetFixedAsset(ctx, sqlc.GetFixedAssetParams{BusinessID: b.ID, ID: id}); err != nil {
			return cur, err
		}
	}
	return out, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "fixed_asset", EntityID: id, Summary: out.Number + " " + out.Name})
}

// DeleteAsset removes an asset that has no posted depreciation and is not
// disposed, reversing its acquisition entry.
func DeleteAsset(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	a, err := qs.GetFixedAssetForUpdate(ctx, sqlc.GetFixedAssetForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if a.Status == StatusDisposed {
		return httpjson.Conflict("asset_disposed", "undo the disposal before deleting the asset")
	}
	n, err := qs.CountLiveDepreciations(ctx, sqlc.CountLiveDepreciationsParams{BusinessID: b.ID, AssetID: id})
	if err != nil {
		return err
	}
	if n > 0 {
		return httpjson.Conflict("depreciation_posted", "reset the asset's depreciation before deleting it")
	}
	if a.AcquisitionMode == "credit" {
		if err := tenancy.CheckLockDate(ctx, acquisitionDate(a)); err != nil {
			return err
		}
	}
	if err := ledger.ReverseSource(ctx, q, SourceAcquisition, id); err != nil {
		return err
	}
	if _, err := qs.DeleteFixedAsset(ctx, sqlc.DeleteFixedAssetParams{BusinessID: b.ID, ID: id}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: "fixed_asset", EntityID: id, Summary: a.Number + " " + a.Name})
}

// statusFor is the non-disposed status given how many schedule months remain
// unposted.
func statusFor(a sqlc.FixedAsset, pending int) string {
	if a.Status == StatusDisposed {
		return StatusDisposed
	}
	if a.Method != NoDepreciation && pending == 0 {
		return StatusFullyDepreciated
	}
	return StatusActive
}

// pendingRows returns the commercial schedule months not yet posted.
func pendingRows(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset) ([]Row, error) {
	live, err := sqlc.New(q).ListLiveDepreciations(ctx, sqlc.ListLiveDepreciationsParams{BusinessID: a.BusinessID, AssetID: a.ID})
	if err != nil {
		return nil, err
	}
	posted := make(map[string]bool, len(live))
	for _, l := range live {
		posted[MonthOf(l.Period).String()] = true
	}
	var out []Row
	for _, r := range CommercialPlanFor(a).Rows() {
		if !posted[r.Month.String()] {
			out = append(out, r)
		}
	}
	return out, nil
}

func refreshStatus(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset) error {
	pending, err := pendingRows(ctx, q, a)
	if err != nil {
		return err
	}
	s := statusFor(a, len(pending))
	if s == a.Status {
		return nil
	}
	return sqlc.New(q).SetFixedAssetStatus(ctx, sqlc.SetFixedAssetStatusParams{BusinessID: a.BusinessID, ID: a.ID, Status: s})
}

// PostedMonth is one depreciation month posted by a run.
type PostedMonth struct {
	AssetID uuid.UUID       `json:"asset_id"`
	Number  string          `json:"number"`
	Month   Month           `json:"month"`
	Amount  decimal.Decimal `json:"amount"`
	EntryID *uuid.UUID      `json:"entry_id"`
}

// depreciate posts the asset's unposted commercial months through through.
// Each month is one journal entry dated the month end. A month inside the
// locked period refuses the whole call.
func depreciate(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset, through Month) ([]PostedMonth, error) {
	pending, err := pendingRows(ctx, q, a)
	if err != nil {
		return nil, err
	}
	qs := sqlc.New(q)
	var out []PostedMonth
	for _, r := range pending {
		if r.Month.After(through.Time) {
			break
		}
		date := r.Month.End()
		if err := tenancy.CheckLockDate(ctx, date); err != nil {
			return nil, httpjson.Conflict("period_locked", fmt.Sprintf("%s: depreciation for %s falls in a locked period", a.Number, r.Month))
		}
		desc := "Penyusutan " + a.Name + " " + r.Month.String()
		id, err := ledger.Post(ctx, q, ledger.Entry{
			Date: date, SourceType: SourceDepreciation, SourceID: &a.ID, SourceNumber: a.Number, Memo: desc,
			Lines: []ledger.Line{ledger.Dr(a.ExpenseAccountID, r.Amount, desc), ledger.Cr(a.AccumulatedAccountID, r.Amount, desc)},
		})
		if err != nil {
			return nil, err
		}
		var entryID *uuid.UUID
		if id != uuid.Nil {
			entryID = &id
		}
		if err := qs.InsertAssetDepreciation(ctx, sqlc.InsertAssetDepreciationParams{
			BusinessID: a.BusinessID, AssetID: a.ID, Period: r.Month.Time, Amount: r.Amount, EntryID: entryID,
		}); err != nil {
			if dbx.IsUniqueViolation(err) {
				return nil, httpjson.Conflict("depreciation_running", "depreciation for this asset is being posted by another request")
			}
			return nil, err
		}
		out = append(out, PostedMonth{AssetID: a.ID, Number: a.Number, Month: r.Month, Amount: r.Amount, EntryID: entryID})
	}
	if a.Status != StatusDisposed && len(out) == len(pending) {
		if err := qs.SetFixedAssetStatus(ctx, sqlc.SetFixedAssetStatusParams{BusinessID: a.BusinessID, ID: a.ID, Status: statusFor(a, 0)}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RunResult is the outcome of a depreciation run.
type RunResult struct {
	Through Month           `json:"through"`
	Posted  []PostedMonth   `json:"posted"`
	Total   decimal.Decimal `json:"total"`
	// Skipped lists assets whose next month due falls on or before the lock
	// date. They are left alone so the rest of the run can post.
	Skipped []SkippedAsset `json:"skipped"`
}

// SkippedAsset is an asset a run left out because its months are locked.
type SkippedAsset struct {
	AssetID uuid.UUID `json:"asset_id"`
	Number  string    `json:"number"`
	From    Month     `json:"from"`
}

// RunDepreciation posts every active asset's commercial depreciation through
// the given month. It is idempotent: months already posted are skipped.
// Assets whose first due month is locked are skipped and reported; when every
// due asset is locked the run is refused with period_locked.
func RunDepreciation(ctx context.Context, q dbx.Querier, through Month) (RunResult, error) {
	b := tenancy.From(ctx)
	res := RunResult{Through: through, Posted: []PostedMonth{}, Total: money.Zero, Skipped: []SkippedAsset{}}
	list, err := sqlc.New(q).ListDepreciableAssetsForUpdate(ctx, b.ID)
	if err != nil {
		return res, err
	}
	for _, a := range list {
		if b.LockDate != nil {
			pending, err := pendingRows(ctx, q, a)
			if err != nil {
				return res, err
			}
			if len(pending) > 0 && !pending[0].Month.After(through.Time) && !pending[0].Month.End().After(*b.LockDate) {
				res.Skipped = append(res.Skipped, SkippedAsset{AssetID: a.ID, Number: a.Number, From: pending[0].Month})
				continue
			}
		}
		posted, err := depreciate(ctx, q, a, through)
		if err != nil {
			return res, err
		}
		for _, p := range posted {
			res.Total = res.Total.Add(p.Amount)
		}
		res.Posted = append(res.Posted, posted...)
	}
	if len(res.Posted) == 0 && len(res.Skipped) > 0 {
		return res, httpjson.Conflict("period_locked", fmt.Sprintf("%s: depreciation for %s falls in a locked period", res.Skipped[0].Number, res.Skipped[0].From))
	}
	if len(res.Posted) > 0 {
		if err := audit.Record(ctx, q, audit.Entry{Action: "post", Entity: "depreciation_run",
			Summary: fmt.Sprintf("Penyusutan s.d. %s: %d bulan, Rp%s", through, len(res.Posted), res.Total.StringFixed(0))}); err != nil {
			return res, err
		}
	}
	return res, nil
}

// DueAsset is an asset with depreciation months waiting to be posted.
type DueAsset struct {
	AssetID uuid.UUID       `json:"asset_id"`
	Number  string          `json:"number"`
	Name    string          `json:"name"`
	From    Month           `json:"from"`
	Months  int             `json:"months"`
	Amount  decimal.Decimal `json:"amount"`
	// Locked is true when the first month due ends on or before the
	// business lock date, so running depreciation for it would be refused.
	Locked bool `json:"locked"`
}

// Due lists assets with unposted depreciation through the given month.
func Due(ctx context.Context, q dbx.Querier, through Month) ([]DueAsset, error) {
	b := tenancy.From(ctx)
	list, err := sqlc.New(q).ListFixedAssets(ctx, sqlc.ListFixedAssetsParams{BusinessID: b.ID, Status: ptr(StatusActive)})
	if err != nil {
		return nil, err
	}
	out := []DueAsset{}
	for _, a := range list {
		if a.Method == NoDepreciation {
			continue
		}
		pending, err := pendingRows(ctx, q, a)
		if err != nil {
			return nil, err
		}
		var due DueAsset
		for _, r := range pending {
			if r.Month.After(through.Time) {
				break
			}
			if due.Months == 0 {
				due = DueAsset{AssetID: a.ID, Number: a.Number, Name: a.Name, From: r.Month, Amount: money.Zero}
			}
			due.Months++
			due.Amount = due.Amount.Add(r.Amount)
		}
		if due.Months > 0 {
			due.Locked = b.LockDate != nil && !due.From.End().After(*b.LockDate)
			out = append(out, due)
		}
	}
	return out, nil
}

func ptr[T any](v T) *T { return &v }

// DisposalInput sells or writes off an asset.
type DisposalInput struct {
	Date      datex.Date      `json:"date"`
	Type      string          `json:"type"` // sale | write_off
	Proceeds  decimal.Decimal `json:"proceeds"`
	AccountID *uuid.UUID      `json:"account_id"` // cash/bank or receivable receiving the proceeds
	ContactID *uuid.UUID      `json:"contact_id"` // buyer, put on the proceeds line
}

// accumulatedThrough is the asset's accumulated commercial depreciation: the
// opening amount plus every live posted month.
func accumulated(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset) (money.D, error) {
	live, err := sqlc.New(q).ListLiveDepreciations(ctx, sqlc.ListLiveDepreciationsParams{BusinessID: a.BusinessID, AssetID: a.ID})
	if err != nil {
		return money.Zero, err
	}
	s := a.OpeningAccumulated
	for _, l := range live {
		s = s.Add(l.Amount)
	}
	return s, nil
}

// Dispose posts depreciation through the disposal month, then
// Dr accumulated depreciation, Dr proceeds account, Cr asset cost, with the
// difference to the mapped disposal gain or loss account.
func Dispose(ctx context.Context, q dbx.Querier, id uuid.UUID, in DisposalInput) (sqlc.FixedAsset, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	a, err := qs.GetFixedAssetForUpdate(ctx, sqlc.GetFixedAssetForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return a, httpjson.ErrNotFound
		}
		return a, err
	}
	if a.Status == StatusDisposed {
		return a, httpjson.Conflict("asset_disposed", "this asset is already disposed")
	}
	f := map[string]string{}
	if in.Date.IsZero() {
		f["date"] = "required"
	} else if in.Date.Before(acquisitionDate(a)) {
		f["date"] = "before_acquisition"
	}
	if in.Type == "" {
		in.Type = "sale"
		if in.Proceeds.IsZero() {
			in.Type = "write_off"
		}
	}
	if in.Type != "sale" && in.Type != "write_off" {
		f["type"] = "invalid_type"
	}
	in.Proceeds = money.Round2(in.Proceeds)
	if in.Proceeds.IsNegative() || (in.Type == "write_off" && !in.Proceeds.IsZero()) {
		f["proceeds"] = "invalid_amount"
	}
	if in.Proceeds.IsPositive() && in.AccountID == nil {
		f["account_id"] = "required"
	}
	if in.AccountID != nil {
		acc, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: *in.AccountID})
		if err != nil {
			f["account_id"] = "not_found"
		} else if acc.IsHeader || acc.IsArchived {
			f["account_id"] = "header_or_archived"
		}
	}
	if len(f) > 0 {
		return a, httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, in.Date.Time); err != nil {
		return a, err
	}
	if a.Method != NoDepreciation {
		if _, err := depreciate(ctx, q, a, MonthOf(in.Date.Time)); err != nil {
			return a, err
		}
	}
	acc, err := accumulated(ctx, q, a)
	if err != nil {
		return a, err
	}
	desc := "Pelepasan " + a.Name
	lines := []ledger.Line{
		ledger.Dr(a.AccumulatedAccountID, acc, desc),
		ledger.Cr(a.AssetAccountID, a.Cost, desc),
	}
	if in.Proceeds.IsPositive() {
		lines = append(lines, ledger.Dr(*in.AccountID, in.Proceeds, desc).WithContact(in.ContactID))
	}
	gain := in.Proceeds.Add(acc).Sub(a.Cost)
	switch {
	case gain.IsPositive():
		gl, err := ledger.Mapped(ctx, q, "asset_disposal_gain")
		if err != nil {
			return a, err
		}
		lines = append(lines, ledger.Cr(gl, gain, "Laba pelepasan "+a.Name))
	case gain.IsNegative():
		gl, err := ledger.Mapped(ctx, q, "asset_disposal_loss")
		if err != nil {
			return a, err
		}
		lines = append(lines, ledger.Dr(gl, gain.Neg(), "Rugi pelepasan "+a.Name))
	}
	if _, err := ledger.Post(ctx, q, ledger.Entry{
		Date: in.Date.Time, SourceType: SourceDisposal, SourceID: &a.ID, SourceNumber: a.Number, Memo: desc, Lines: lines,
	}); err != nil {
		return a, err
	}
	typ := in.Type
	out, err := qs.SetFixedAssetDisposal(ctx, sqlc.SetFixedAssetDisposalParams{
		BusinessID: b.ID, ID: id, DisposalDate: &in.Date.Time, DisposalType: &typ, DisposalProceeds: in.Proceeds,
		DisposalAccountID: in.AccountID, DisposalContactID: in.ContactID, DisposalGainLoss: gain,
	})
	if err != nil {
		return a, err
	}
	return out, audit.Record(ctx, q, audit.Entry{Action: "dispose", Entity: "fixed_asset", EntityID: id,
		Summary: fmt.Sprintf("%s %s %s Rp%s", a.Number, a.Name, typ, in.Proceeds.StringFixed(0))})
}

// UndoDisposal reverses the disposal entry and puts the asset back in
// service. Depreciation posted up to the disposal month stays.
func UndoDisposal(ctx context.Context, q dbx.Querier, id uuid.UUID) (sqlc.FixedAsset, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	a, err := qs.GetFixedAssetForUpdate(ctx, sqlc.GetFixedAssetForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return a, httpjson.ErrNotFound
		}
		return a, err
	}
	if a.Status != StatusDisposed || a.DisposalDate == nil {
		return a, httpjson.Conflict("not_disposed", "this asset is not disposed")
	}
	if err := tenancy.CheckLockDate(ctx, *a.DisposalDate); err != nil {
		return a, err
	}
	if err := ledger.ReverseSource(ctx, q, SourceDisposal, id); err != nil {
		return a, err
	}
	a.Status, a.DisposalDate = StatusActive, nil
	pending, err := pendingRows(ctx, q, a)
	if err != nil {
		return a, err
	}
	if err := qs.ClearFixedAssetDisposal(ctx, sqlc.ClearFixedAssetDisposalParams{BusinessID: b.ID, ID: id, Status: statusFor(a, len(pending))}); err != nil {
		return a, err
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: "undo_dispose", Entity: "fixed_asset", EntityID: id, Summary: a.Number + " " + a.Name}); err != nil {
		return a, err
	}
	return qs.GetFixedAsset(ctx, sqlc.GetFixedAssetParams{BusinessID: b.ID, ID: id})
}

// ResetDepreciation reverses every live depreciation month of the asset
// posted on a date after after (zero: all of them). Each reversal is dated
// like the entry it reverses, so a locked month refuses the reset.
func ResetDepreciation(ctx context.Context, q dbx.Querier, id uuid.UUID, after time.Time) (int, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	a, err := qs.GetFixedAssetForUpdate(ctx, sqlc.GetFixedAssetForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return 0, httpjson.ErrNotFound
		}
		return 0, err
	}
	if a.Status == StatusDisposed {
		return 0, httpjson.Conflict("asset_disposed", "undo the disposal before resetting depreciation")
	}
	live, err := qs.ListLiveDepreciations(ctx, sqlc.ListLiveDepreciationsParams{BusinessID: b.ID, AssetID: id})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range live {
		date := MonthOf(l.Period).End()
		if !after.IsZero() && !date.After(after) {
			continue
		}
		if err := tenancy.CheckLockDate(ctx, date); err != nil {
			return 0, err
		}
		if l.EntryID != nil {
			if _, err := ledger.Reverse(ctx, q, *l.EntryID, date); err != nil {
				return 0, err
			}
		}
		if err := qs.MarkDepreciationReversed(ctx, sqlc.MarkDepreciationReversedParams{BusinessID: b.ID, ID: l.ID}); err != nil {
			return 0, err
		}
		n++
	}
	if n > 0 {
		if err := refreshStatus(ctx, q, a); err != nil {
			return 0, err
		}
		s := "all"
		if !after.IsZero() {
			s = "after " + after.Format(datex.Layout)
		}
		if err := audit.Record(ctx, q, audit.Entry{Action: "reverse", Entity: "depreciation", EntityID: id,
			Summary: fmt.Sprintf("%s: %d bulan (%s)", a.Number, n, s)}); err != nil {
			return 0, err
		}
	}
	return n, nil
}
