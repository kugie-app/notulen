package expenses

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Report builds "expenses by account" (groupBy "account") or "expenses by
// payee" (groupBy "payee") for non-void expenses dated in [from, to]. Cost is
// what was debited to the expense account (DPP, plus PPN when not
// creditable); PPN is the creditable input VAT.
func Report(ctx context.Context, q dbx.Querier, from, to time.Time, groupBy, lang string) (*export.Report, error) {
	b := tenancy.From(ctx)
	var key, label string
	switch groupBy {
	case "", "account":
		groupBy, key, label = "account", "a.code || ' ' || a.name", "Akun"
		if lang == "en" {
			label = "Account"
		}
	case "payee":
		key, label = "COALESCE(c.name, '(tanpa penerima)')", "Penerima"
		if lang == "en" {
			key, label = "COALESCE(c.name, '(no payee)')", "Payee"
		}
	default:
		return nil, httpjson.Invalid(map[string]string{"group_by": "invalid"})
	}
	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT %s AS grp, count(DISTINCT e.id),
		       COALESCE(sum(l.total - CASE WHEN l.ppn_creditable THEN l.ppn ELSE 0 END), 0),
		       COALESCE(sum(CASE WHEN l.ppn_creditable THEN l.ppn ELSE 0 END), 0),
		       COALESCE(sum(l.total), 0)
		FROM expense_lines l
		JOIN expenses e ON e.id = l.expense_id
		JOIN accounts a ON a.id = l.account_id
		LEFT JOIN contacts c ON c.id = e.contact_id
		WHERE e.business_id = $1 AND e.status <> 'void' AND e.date BETWEEN $2 AND $3
		GROUP BY grp ORDER BY grp`, key), b.ID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	title := "Biaya per akun"
	if groupBy == "payee" {
		title = "Biaya per penerima"
	}
	cols := []export.Column{{Key: "group", Label: label, Type: export.Text}, {Key: "count", Label: "Jumlah transaksi", Type: export.Number},
		{Key: "cost", Label: "Biaya", Type: export.Money}, {Key: "ppn", Label: "PPN masukan", Type: export.Money}, {Key: "total", Label: "Total", Type: export.Money}}
	if lang == "en" {
		title = "Expenses by account"
		if groupBy == "payee" {
			title = "Expenses by payee"
		}
		cols[1].Label, cols[2].Label, cols[3].Label = "Transactions", "Cost", "Input VAT"
	}
	rep := &export.Report{Kind: "expenses_by_" + groupBy, Title: title, Business: b.Name, Lang: lang, Columns: cols,
		Period: from.Format(datexLayout) + " – " + to.Format(datexLayout), FileName: title + "_" + to.Format(datexLayout)}
	tc, tp, tt, tn := money.Zero, money.Zero, money.Zero, int64(0)
	for rows.Next() {
		var g string
		var n int64
		var cost, ppn, total decimal.Decimal
		if err := rows.Scan(&g, &n, &cost, &ppn, &total); err != nil {
			return nil, err
		}
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{g, decimal.NewFromInt(n), cost, ppn, total}})
		tc, tp, tt, tn = tc.Add(cost), tp.Add(ppn), tt.Add(total), tn+n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{"Total", decimal.NewFromInt(tn), tc, tp, tt}}}
	return rep, nil
}

const datexLayout = "2006-01-02"

func (h *handlers) report(w http.ResponseWriter, r *http.Request) error {
	if err := tenancy.Check(r.Context(), tenancy.ModReports, tenancy.View); err != nil {
		return err
	}
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, -1)
	if f, err := dateParam(r, "from"); err != nil {
		return err
	} else if f != nil {
		from = *f
	}
	if t, err := dateParam(r, "to"); err != nil {
		return err
	} else if t != nil {
		to = *t
	}
	rep, err := Report(r.Context(), h.d.Pool, from, to, r.URL.Query().Get("group_by"), r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// overdueSource lists pay-later expenses past their due date.
func overdueSource(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	today := wibToday(time.Now())
	var n int
	var total decimal.Decimal
	var oldest *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount_due - amount_paid), 0), min(due_date) FROM expenses
		WHERE business_id = $1 AND status IN ('unpaid','partial') AND due_date < $2`, b.ID, today).Scan(&n, &total, &oldest); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	return []app.Action{{
		Key: "expenses_overdue", Kind: "expenses_overdue", Tone: "negative", Priority: 10, Count: n, Amount: &total, DueDate: oldest,
		Title:  fmt.Sprintf("%d biaya lewat jatuh tempo", n),
		Detail: "Total Rp " + export.FormatAmount(total, 0, "id"), Label: "Bayar",
		TitleEn:  fmt.Sprintf("%d overdue %s", n, map[bool]string{true: "expense", false: "expenses"}[n == 1]),
		DetailEn: "Total Rp " + export.FormatAmount(total, 0, "en"), LabelEn: "Pay",
		Entity: "expense", Path: "/expenses?status=open", Module: tenancy.ModExpenses,
	}}, nil
}
