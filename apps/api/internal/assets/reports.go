package assets

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// postedSums returns live posted depreciation per asset for months whose
// posting date (month end) is in [from, to]. Zero bounds are open.
func postedSums(ctx context.Context, q dbx.Querier, businessID uuid.UUID, from, to time.Time) (map[uuid.UUID]decimal.Decimal, error) {
	var f, t *time.Time
	if !from.IsZero() {
		f = &from
	}
	if !to.IsZero() {
		t = &to
	}
	rows, err := q.Query(ctx, `
		SELECT asset_id, sum(amount) FROM asset_depreciations
		WHERE business_id = $1 AND reversed_at IS NULL
		  AND ($2::date IS NULL OR (period + interval '1 month - 1 day')::date >= $2)
		  AND ($3::date IS NULL OR (period + interval '1 month - 1 day')::date <= $3)
		GROUP BY asset_id`, businessID, f, t)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]decimal.Decimal{}
	for rows.Next() {
		var id uuid.UUID
		var s decimal.Decimal
		if err := rows.Scan(&id, &s); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

// AssetView is an asset with its accumulated depreciation and book value.
type AssetView struct {
	sqlc.FixedAsset
	AccumulatedDepreciation decimal.Decimal `json:"accumulated_depreciation"`
	BookValue               decimal.Decimal `json:"book_value"`
}

func view(a sqlc.FixedAsset, posted decimal.Decimal) AssetView {
	acc := a.OpeningAccumulated.Add(posted)
	return AssetView{FixedAsset: a, AccumulatedDepreciation: acc, BookValue: a.Cost.Sub(acc)}
}

// RegisterRow is one asset in the register.
type RegisterRow struct {
	ID              uuid.UUID       `json:"id"`
	Number          string          `json:"number"`
	Name            string          `json:"name"`
	Location        string          `json:"location"`
	Status          string          `json:"status"`
	AcquisitionDate datex.Date      `json:"acquisition_date"`
	Method          string          `json:"method"`
	UsefulLife      int32           `json:"useful_life_months"`
	Cost            decimal.Decimal `json:"cost"`
	Accumulated     decimal.Decimal `json:"accumulated"`
	BookValue       decimal.Decimal `json:"book_value"`
}

// RegisterCategory groups register rows.
type RegisterCategory struct {
	CategoryID  *uuid.UUID      `json:"category_id"`
	Name        string          `json:"name"`
	Assets      []RegisterRow   `json:"assets"`
	Cost        decimal.Decimal `json:"cost"`
	Accumulated decimal.Decimal `json:"accumulated"`
	BookValue   decimal.Decimal `json:"book_value"`
}

// RegisterReport is the asset register as of a date.
type RegisterReport struct {
	AsOf        datex.Date         `json:"as_of"`
	Categories  []RegisterCategory `json:"categories"`
	Cost        decimal.Decimal    `json:"cost"`
	Accumulated decimal.Decimal    `json:"accumulated"`
	BookValue   decimal.Decimal    `json:"book_value"`
}

// Register lists assets held on asOf (acquired on or before it and not yet
// disposed) with cost, accumulated depreciation and book value, by category.
func Register(ctx context.Context, q dbx.Querier, asOf time.Time) (RegisterReport, error) {
	b := tenancy.From(ctx)
	rep := RegisterReport{AsOf: datex.Of(asOf), Categories: []RegisterCategory{}, Cost: money.Zero, Accumulated: money.Zero, BookValue: money.Zero}
	qs := sqlc.New(q)
	list, err := qs.ListFixedAssets(ctx, sqlc.ListFixedAssetsParams{BusinessID: b.ID})
	if err != nil {
		return rep, err
	}
	cats, err := qs.ListAssetCategories(ctx, b.ID)
	if err != nil {
		return rep, err
	}
	sums, err := postedSums(ctx, q, b.ID, time.Time{}, asOf)
	if err != nil {
		return rep, err
	}
	idx := map[uuid.UUID]int{}
	uncategorised := -1
	for _, a := range list {
		if a.AcquisitionDate.After(asOf) || (a.DisposalDate != nil && !a.DisposalDate.After(asOf)) {
			continue
		}
		acc := sums[a.ID]
		if a.OpeningAsOf != nil && !a.OpeningAsOf.After(asOf) {
			acc = acc.Add(a.OpeningAccumulated)
		}
		row := RegisterRow{ID: a.ID, Number: a.Number, Name: a.Name, Location: a.Location, Status: a.Status,
			AcquisitionDate: datex.Of(a.AcquisitionDate), Method: a.Method, UsefulLife: a.UsefulLifeMonths,
			Cost: a.Cost, Accumulated: acc, BookValue: a.Cost.Sub(acc)}
		i := uncategorised
		if a.CategoryID != nil {
			if j, ok := idx[*a.CategoryID]; ok {
				i = j
			} else {
				name := ""
				for _, c := range cats {
					if c.ID == *a.CategoryID {
						name = c.Name
					}
				}
				rep.Categories = append(rep.Categories, RegisterCategory{CategoryID: a.CategoryID, Name: name, Cost: money.Zero, Accumulated: money.Zero, BookValue: money.Zero})
				i = len(rep.Categories) - 1
				idx[*a.CategoryID] = i
			}
		} else if i < 0 {
			rep.Categories = append(rep.Categories, RegisterCategory{Name: "", Cost: money.Zero, Accumulated: money.Zero, BookValue: money.Zero})
			i = len(rep.Categories) - 1
			uncategorised = i
		}
		c := &rep.Categories[i]
		c.Assets = append(c.Assets, row)
		c.Cost, c.Accumulated, c.BookValue = c.Cost.Add(row.Cost), c.Accumulated.Add(acc), c.BookValue.Add(row.BookValue)
		rep.Cost, rep.Accumulated, rep.BookValue = rep.Cost.Add(row.Cost), rep.Accumulated.Add(acc), rep.BookValue.Add(row.BookValue)
	}
	return rep, nil
}

// FiscalRow compares one asset's commercial and fiscal depreciation for a
// tax year. Correction = commercial - fiscal: positive is a koreksi fiskal
// positif (adds to taxable income), negative a koreksi negatif.
type FiscalRow struct {
	AssetID             uuid.UUID       `json:"asset_id"`
	Number              string          `json:"number"`
	Name                string          `json:"name"`
	AcquisitionDate     datex.Date      `json:"acquisition_date"`
	FiscalGroup         string          `json:"fiscal_group"`
	FiscalMethod        string          `json:"fiscal_method"`
	Cost                decimal.Decimal `json:"cost"`
	Commercial          decimal.Decimal `json:"commercial"`           // posted to the ledger in the year
	CommercialScheduled decimal.Decimal `json:"commercial_scheduled"` // per schedule, posted or not
	Fiscal              decimal.Decimal `json:"fiscal"`
	Correction          decimal.Decimal `json:"correction"`
	FiscalAccumulated   decimal.Decimal `json:"fiscal_accumulated"` // at the end of the tax year
	FiscalBookValue     decimal.Decimal `json:"fiscal_book_value"`
}

// FiscalReport is the annual commercial vs fiscal depreciation comparison.
type FiscalReport struct {
	Year       int             `json:"year"`
	From       Month           `json:"from"`
	To         Month           `json:"to"`
	Rows       []FiscalRow     `json:"rows"`
	Commercial decimal.Decimal `json:"commercial"`
	Fiscal     decimal.Decimal `json:"fiscal"`
	Correction decimal.Decimal `json:"correction"`
}

// Fiscal computes the koreksi fiskal on depreciation for the tax year that
// starts in year (at the business's fiscal year start month).
func FiscalCorrection(ctx context.Context, q dbx.Querier, year int) (FiscalReport, error) {
	b := tenancy.From(ctx)
	fys, err := fiscalYearStart(ctx, q, b.ID)
	if err != nil {
		return FiscalReport{}, err
	}
	from := Month{time.Date(year, time.Month(fys), 1, 0, 0, 0, 0, time.UTC)}
	to := from.Add(11)
	rep := FiscalReport{Year: year, From: from, To: to, Rows: []FiscalRow{}, Commercial: money.Zero, Fiscal: money.Zero, Correction: money.Zero}
	list, err := sqlc.New(q).ListFixedAssets(ctx, sqlc.ListFixedAssetsParams{BusinessID: b.ID})
	if err != nil {
		return rep, err
	}
	sums, err := postedSums(ctx, q, b.ID, from.Time, to.End())
	if err != nil {
		return rep, err
	}
	inYear := func(m Month) bool { return !m.Before(from.Time) && !m.After(to.Time) }
	for _, a := range list {
		if a.AcquisitionDate.After(to.End()) || (a.DisposalDate != nil && a.DisposalDate.Before(from.Time)) {
			continue
		}
		row := FiscalRow{AssetID: a.ID, Number: a.Number, Name: a.Name, AcquisitionDate: datex.Of(a.AcquisitionDate),
			FiscalGroup: a.FiscalGroup, FiscalMethod: a.FiscalMethod, Cost: a.Cost,
			Commercial: sums[a.ID].Round(2), CommercialScheduled: money.Zero, Fiscal: money.Zero, FiscalAccumulated: a.OpeningFiscalAccumulated}
		for _, r := range CommercialPlanFor(a).Rows() {
			if inYear(r.Month) {
				row.CommercialScheduled = row.CommercialScheduled.Add(r.Amount)
			}
		}
		for _, r := range FiscalPlanFor(a, fys).Rows() {
			if r.Month.After(to.Time) {
				break
			}
			if inYear(r.Month) {
				row.Fiscal = row.Fiscal.Add(r.Amount)
			}
			row.FiscalAccumulated = r.Accumulated
		}
		row.FiscalBookValue = a.Cost.Sub(row.FiscalAccumulated)
		row.Correction = row.Commercial.Sub(row.Fiscal)
		rep.Rows = append(rep.Rows, row)
		rep.Commercial = rep.Commercial.Add(row.Commercial)
		rep.Fiscal = rep.Fiscal.Add(row.Fiscal)
		rep.Correction = rep.Correction.Add(row.Correction)
	}
	return rep, nil
}

// ScheduleRow is a commercial schedule month with its posting state.
type ScheduleRow struct {
	Row
	Posted bool `json:"posted"`
}

// Schedule is an asset's two depreciation books month by month.
type Schedule struct {
	Asset           AssetView     `json:"asset"`
	Commercial      []ScheduleRow `json:"commercial"`
	Fiscal          []Row         `json:"fiscal"`
	FiscalYearStart int           `json:"fiscal_year_start"`
}

// AssetSchedule returns the commercial and fiscal schedules of an asset.
func AssetSchedule(ctx context.Context, q dbx.Querier, a sqlc.FixedAsset) (Schedule, error) {
	fys, err := fiscalYearStart(ctx, q, a.BusinessID)
	if err != nil {
		return Schedule{}, err
	}
	live, err := sqlc.New(q).ListLiveDepreciations(ctx, sqlc.ListLiveDepreciationsParams{BusinessID: a.BusinessID, AssetID: a.ID})
	if err != nil {
		return Schedule{}, err
	}
	posted := map[string]bool{}
	sum := money.Zero
	for _, l := range live {
		posted[MonthOf(l.Period).String()] = true
		sum = sum.Add(l.Amount)
	}
	s := Schedule{Asset: view(a, sum), Commercial: []ScheduleRow{}, Fiscal: FiscalPlanFor(a, fys).Rows(), FiscalYearStart: fys}
	if s.Fiscal == nil {
		s.Fiscal = []Row{}
	}
	for _, r := range CommercialPlanFor(a).Rows() {
		s.Commercial = append(s.Commercial, ScheduleRow{Row: r, Posted: posted[r.Month.String()]})
	}
	return s, nil
}
