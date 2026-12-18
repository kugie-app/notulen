package vat

import (
	"context"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/portfolio"
)

func init() {
	portfolio.RegisterVATPeriodSource(lastReportedPeriods)
}

// lastReportedPeriods returns each business's latest closed (reported) VAT
// period as "YYYY-MM", for the accountant portfolio.
func lastReportedPeriods(ctx context.Context, q dbx.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := q.Query(ctx, `SELECT business_id, to_char(max(period), 'YYYY-MM') FROM vat_periods
		WHERE business_id = ANY($1) AND status = 'reported' GROUP BY business_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}
