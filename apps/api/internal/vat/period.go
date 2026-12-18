package vat

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	numbering.Prefixes["vat_period"] = "PPN"
}

// PeriodRow is a stored VAT period.
type PeriodRow struct {
	ID          uuid.UUID  `json:"id"`
	Period      string     `json:"period"`
	Number      string     `json:"number"`
	Status      string     `json:"status"`
	OutputDPP   money.D    `json:"output_dpp"`
	OutputPPN   money.D    `json:"output_ppn"`
	OutputPPnBM money.D    `json:"output_ppnbm"`
	InputDPP    money.D    `json:"input_dpp"`
	InputPPN    money.D    `json:"input_ppn"`
	NetPPN      money.D    `json:"net_ppn"`
	ReportedAt  *time.Time `json:"reported_at"`
	ReopenedAt  *time.Time `json:"reopened_at"`
}

const periodCols = `id, to_char(period, 'YYYY-MM'), number, status, output_dpp, output_ppn, output_ppnbm, input_dpp, input_ppn, net_ppn, reported_at, reopened_at`

func scanPeriod(row interface{ Scan(...any) error }) (PeriodRow, error) {
	var p PeriodRow
	err := row.Scan(&p.ID, &p.Period, &p.Number, &p.Status, &p.OutputDPP, &p.OutputPPN, &p.OutputPPnBM, &p.InputDPP, &p.InputPPN, &p.NetPPN, &p.ReportedAt, &p.ReopenedAt)
	return p, err
}

// ListPeriods returns the stored periods, newest first.
func ListPeriods(ctx context.Context, q dbx.Querier) ([]PeriodRow, error) {
	rows, err := q.Query(ctx, `SELECT `+periodCols+` FROM vat_periods WHERE business_id = $1 ORDER BY period DESC`, tenancy.From(ctx).ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PeriodRow{}
	for rows.Next() {
		p, err := scanPeriod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Close marks p reported: it stores the worksheet totals and a snapshot and
// tax-locks the month. q must be a transaction.
func Close(ctx context.Context, q dbx.Querier, p Period) (PeriodRow, error) {
	b := tenancy.From(ctx)
	if p.Start.After(time.Now()) {
		return PeriodRow{}, httpjson.Conflict("vat_period_future", "a VAT period can only be closed once it has started")
	}
	var status, number string
	err := q.QueryRow(ctx, `SELECT status, number FROM vat_periods WHERE business_id = $1 AND period = $2 FOR UPDATE`, b.ID, p.Start).Scan(&status, &number)
	if err != nil && !dbx.IsNoRows(err) {
		return PeriodRow{}, err
	}
	if status == "reported" {
		return PeriodRow{}, httpjson.Conflict("vat_period_reported", "this VAT period is already reported")
	}
	if number == "" {
		if number, err = numbering.Next(ctx, q, b.ID, "vat_period", p.Start); err != nil {
			return PeriodRow{}, err
		}
	}
	ws, err := Compute(ctx, q, p)
	if err != nil {
		return PeriodRow{}, err
	}
	var by *uuid.UUID
	if b.UserID != uuid.Nil {
		by = &b.UserID
	}
	o, in := ws.Output, ws.Input
	row, err := scanPeriod(q.QueryRow(ctx, `
		INSERT INTO vat_periods (business_id, period, number, status, output_dpp, output_ppn, output_ppnbm, input_dpp, input_ppn, net_ppn, snapshot, reported_at, reported_by)
		VALUES ($1, $2, $3, 'reported', $4, $5, $6, $7, $8, $9, $10, now(), $11)
		ON CONFLICT (business_id, period) DO UPDATE SET status = 'reported', output_dpp = EXCLUDED.output_dpp, output_ppn = EXCLUDED.output_ppn,
			output_ppnbm = EXCLUDED.output_ppnbm, input_dpp = EXCLUDED.input_dpp, input_ppn = EXCLUDED.input_ppn, net_ppn = EXCLUDED.net_ppn,
			snapshot = EXCLUDED.snapshot, reported_at = now(), reported_by = EXCLUDED.reported_by, updated_at = now()
		RETURNING `+periodCols,
		b.ID, p.Start, number, o.DPP.Sub(o.ReturnDPP), o.NetPPN, o.PPnBM.Sub(o.ReturnPPnBM), in.DPP.Sub(in.ReturnDPP), in.NetPPN, ws.NetPPN, ws.Snapshot(), by))
	if err != nil {
		return PeriodRow{}, err
	}
	return row, audit.Record(ctx, q, audit.Entry{Action: "lock", Entity: "vat_period", EntityID: row.ID,
		Summary: row.Number + " " + p.String() + " PPN " + ws.Result + " Rp" + ws.NetPPN.Abs().StringFixed(0)})
}

// Reopen unlocks a reported period. Only owners and admins may.
func Reopen(ctx context.Context, q dbx.Querier, p Period) (PeriodRow, error) {
	b := tenancy.From(ctx)
	if b.Role != "owner" && b.Role != "admin" {
		return PeriodRow{}, httpjson.ErrForbidden
	}
	var by *uuid.UUID
	if b.UserID != uuid.Nil {
		by = &b.UserID
	}
	row, err := scanPeriod(q.QueryRow(ctx, `UPDATE vat_periods SET status = 'open', reopened_at = now(), reopened_by = $3, updated_at = now()
		WHERE business_id = $1 AND period = $2 AND status = 'reported' RETURNING `+periodCols, b.ID, p.Start, by))
	if dbx.IsNoRows(err) {
		return PeriodRow{}, httpjson.Conflict("vat_period_not_reported", "this VAT period is not reported")
	}
	if err != nil {
		return PeriodRow{}, err
	}
	return row, audit.Record(ctx, q, audit.Entry{Action: "unlock", Entity: "vat_period", EntityID: row.ID, Summary: row.Number + " " + p.String() + " dibuka kembali"})
}
