// Package portfolio is the accountant's multi-client view (PRO-2004): one
// row per business the signed-in user belongs to, with the figures an
// accountant scans first. Ledger figures come from one grouped query over
// all the user's businesses; only the action count runs per business.
package portfolio

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/actions"
	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "portfolio", User: func(r chi.Router, d *app.Deps) {
		r.Method("GET", "/me/portfolio", httpjson.Handler((&handlers{d}).get))
	}})
}

// VATPeriodSource returns, per business, the last VAT period closed as
// "YYYY-MM". The tax outputs module registers it; until then the field is null.
type VATPeriodSource func(ctx context.Context, q dbx.Querier, businessIDs []uuid.UUID) (map[uuid.UUID]string, error)

var (
	vatMu     sync.RWMutex
	vatSource VATPeriodSource
)

// RegisterVATPeriodSource sets the source of last_vat_period_closed.
func RegisterVATPeriodSource(fn VATPeriodSource) {
	vatMu.Lock()
	defer vatMu.Unlock()
	vatSource = fn
}

// Row is one business in the portfolio. Figures the user may not see (no
// view grant on the module) are null.
type Row struct {
	BusinessID          uuid.UUID  `json:"business_id"`
	Name                string     `json:"name"`
	Role                string     `json:"role"`
	Plan                string     `json:"plan"`
	CashBank            *money.D   `json:"cash_bank"`   // bank module
	Receivables         *money.D   `json:"receivables"` // sales module
	Payables            *money.D   `json:"payables"`    // purchases module
	OverdueInvoices     *int       `json:"overdue_invoices"`
	OverdueBills        *int       `json:"overdue_bills"`
	OverdueCount        int        `json:"overdue_count"`
	LastVATPeriodClosed *string    `json:"last_vat_period_closed"` // tax module, "YYYY-MM"
	OpenActions         int        `json:"open_actions"`
	LockDate            *time.Time `json:"lock_date"`
}

type figures struct {
	cash, ar, ap         money.D
	overdueInv, overdueB int
}

// Build computes the portfolio for userID as of today (WIB).
func Build(ctx context.Context, q dbx.Querier, userID uuid.UUID, today time.Time) ([]Row, error) {
	bizs, err := tenancy.LoadAll(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(bizs))
	if len(bizs) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(bizs))
	for i, b := range bizs {
		ids[i] = b.ID
	}
	figs := map[uuid.UUID]*figures{}
	for _, id := range ids {
		figs[id] = &figures{cash: money.Zero, ar: money.Zero, ap: money.Zero}
	}
	rows, err := q.Query(ctx, `
		SELECT l.business_id,
		       COALESCE(sum(l.debit - l.credit) FILTER (WHERE a.category = 'cash_bank'), 0),
		       COALESCE(sum(l.debit - l.credit) FILTER (WHERE a.category = 'receivable'), 0),
		       COALESCE(sum(l.credit - l.debit) FILTER (WHERE a.category = 'payable'), 0)
		FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = ANY($1) AND a.category IN ('cash_bank','receivable','payable')
		GROUP BY l.business_id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		var c, ar, ap money.D
		if err := rows.Scan(&id, &c, &ar, &ap); err != nil {
			rows.Close()
			return nil, err
		}
		f := figs[id]
		f.cash, f.ar, f.ap = c, ar, ap
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := countInto(ctx, q, `SELECT business_id, count(*) FROM sales_invoices
		WHERE business_id = ANY($1) AND state = 'posted' AND paid_amount < total AND due_date < $2 GROUP BY business_id`,
		ids, today, func(f *figures, n int) { f.overdueInv = n }, figs); err != nil {
		return nil, err
	}
	if err := countInto(ctx, q, `SELECT business_id, count(*) FROM purchase_bills
		WHERE business_id = ANY($1) AND status IN ('open','partial') AND balance > 0 AND due_date < $2 GROUP BY business_id`,
		ids, today, func(f *figures, n int) { f.overdueB = n }, figs); err != nil {
		return nil, err
	}
	var vat map[uuid.UUID]string
	vatMu.RLock()
	src := vatSource
	vatMu.RUnlock()
	if src != nil {
		if vat, err = src(ctx, q, ids); err != nil {
			return nil, err
		}
	}
	for _, b := range bizs {
		f := figs[b.ID]
		r := Row{BusinessID: b.ID, Name: b.Name, Role: b.Role, Plan: b.Plan, LockDate: b.LockDate}
		if b.Can(tenancy.ModBank, tenancy.View) {
			v := f.cash
			r.CashBank = &v
		}
		if b.Can(tenancy.ModSales, tenancy.View) {
			v, n := f.ar, f.overdueInv
			r.Receivables, r.OverdueInvoices = &v, &n
			r.OverdueCount += n
		}
		if b.Can(tenancy.ModPurchases, tenancy.View) {
			v, n := f.ap, f.overdueB
			r.Payables, r.OverdueBills = &v, &n
			r.OverdueCount += n
		}
		if p, ok := vat[b.ID]; ok && b.Can(tenancy.ModTax, tenancy.View) {
			r.LastVATPeriodClosed = &p
		}
		list, err := actions.List(tenancy.With(ctx, b), q, false)
		if err != nil {
			return nil, err
		}
		r.OpenActions = len(list)
		out = append(out, r)
	}
	return out, nil
}

func countInto(ctx context.Context, q dbx.Querier, sql string, ids []uuid.UUID, today time.Time, set func(*figures, int), figs map[uuid.UUID]*figures) error {
	rows, err := q.Query(ctx, sql, ids, today)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		set(figs[id], n)
	}
	return rows.Err()
}

type handlers struct{ d *app.Deps }

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	uid, err := auth.UserIDFromContext(r.Context())
	if err != nil {
		return httpjson.ErrUnauthorized
	}
	rows, err := Build(r.Context(), h.d.Pool, uid, actions.Today())
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"businesses": rows})
	return nil
}
