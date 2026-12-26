package actions

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/assets"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// DefaultTermsDays is the payment term assumed by the ledger-based overdue
// fallback when a contact has none.
const DefaultTermsDays = 30

func rp(d decimal.Decimal) string { return "Rp " + export.FormatAmount(d, 0, "id") }

func rpEn(d decimal.Decimal) string { return "Rp " + export.FormatAmount(d, 0, "en") }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Overdue is a contact's overdue open balance computed from the ledger.
type Overdue struct {
	ContactID uuid.UUID
	Name      string
	Amount    decimal.Decimal
	Oldest    time.Time // due date of the oldest overdue amount
}

// LedgerOverdue ages the open AR (receivable true) or AP balance of every
// contact first-in first-out: payments settle the oldest charges, and what
// is left of a charge is overdue once its date plus the contact's payment
// terms (DefaultTermsDays if none) is before today.
func LedgerOverdue(ctx context.Context, q dbx.Querier, receivable bool, today time.Time) ([]Overdue, error) {
	b := tenancy.From(ctx)
	sign, cats := "l.debit - l.credit", []string{"receivable"}
	if !receivable {
		sign, cats = "l.credit - l.debit", []string{"payable"}
	}
	rows, err := q.Query(ctx, `
		SELECT c.id, c.name, c.payment_terms_days, e.date, `+sign+`
		FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id
		JOIN accounts a ON a.id = l.account_id
		JOIN contacts c ON c.id = l.contact_id
		WHERE l.business_id = $1 AND a.category = ANY($2)
		ORDER BY c.id, e.date, e.created_at, l.line_no`, b.ID, cats)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type charge struct {
		date time.Time
		left decimal.Decimal
	}
	var out []Overdue
	var cur uuid.UUID
	var name string
	var terms int
	var open []charge
	credit := money.Zero
	flush := func() {
		if cur == uuid.Nil {
			return
		}
		o := Overdue{ContactID: cur, Name: name, Amount: money.Zero}
		for _, c := range open {
			due := c.date.AddDate(0, 0, terms)
			if c.left.IsPositive() && due.Before(today) {
				if o.Amount.IsZero() {
					o.Oldest = due
				}
				o.Amount = o.Amount.Add(c.left)
			}
		}
		if o.Amount.IsPositive() {
			out = append(out, o)
		}
	}
	for rows.Next() {
		var id uuid.UUID
		var n string
		var t int32
		var date time.Time
		var amt decimal.Decimal
		if err := rows.Scan(&id, &n, &t, &date, &amt); err != nil {
			return nil, err
		}
		if id != cur {
			flush()
			cur, name, terms, open, credit = id, n, int(t), nil, money.Zero
			if terms == 0 {
				terms = DefaultTermsDays
			}
		}
		if amt.IsPositive() {
			// Apply any unapplied payment first.
			use := decimal.Min(credit, amt)
			credit = credit.Sub(use)
			open = append(open, charge{date, amt.Sub(use)})
			continue
		}
		pay := amt.Neg()
		for i := range open {
			if pay.IsZero() {
				break
			}
			use := decimal.Min(pay, open[i].left)
			open[i].left = open[i].left.Sub(use)
			pay = pay.Sub(use)
		}
		credit = credit.Add(pay)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flush()
	return out, nil
}

func overdueAction(kind string, list []Overdue, today time.Time) []app.Action {
	if len(list) == 0 {
		return nil
	}
	total := money.Zero
	oldest := list[0].Oldest
	for _, o := range list {
		total = total.Add(o.Amount)
		if o.Oldest.Before(oldest) {
			oldest = o.Oldest
		}
	}
	a := app.Action{Key: kind, Kind: kind, Tone: "negative", Priority: 10, Count: len(list), Amount: &total, DueDate: &oldest,
		Detail:   "Total " + rp(total) + fmt.Sprintf(", tertua %d hari", int(today.Sub(oldest).Hours()/24)),
		DetailEn: "Total " + rpEn(total) + fmt.Sprintf(", oldest %d days", int(today.Sub(oldest).Hours()/24))}
	n := len(list)
	if kind == "receivables_overdue" {
		a.Title, a.Label, a.Path, a.Module = fmt.Sprintf("%d pelanggan lewat jatuh tempo", n), "Ingatkan", "/contacts?filter=overdue_receivable", tenancy.ModSales
		a.TitleEn, a.LabelEn = fmt.Sprintf("%d %s overdue", n, plural(n, "customer", "customers")), "Remind"
	} else {
		a.Title, a.Label, a.Path, a.Module = fmt.Sprintf("%d utang ke supplier lewat jatuh tempo", n), "Bayar", "/contacts?filter=overdue_payable", tenancy.ModPurchases
		a.TitleEn, a.LabelEn = fmt.Sprintf("%d supplier %s overdue", n, plural(n, "bill", "bills")), "Pay"
	}
	return []app.Action{a}
}

func receivablesOverdue(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	today := Today()
	list, err := LedgerOverdue(ctx, q, true, today)
	if err != nil {
		return nil, err
	}
	return overdueAction("receivables_overdue", list, today), nil
}

func payablesOverdue(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	today := Today()
	list, err := LedgerOverdue(ctx, q, false, today)
	if err != nil {
		return nil, err
	}
	return overdueAction("payables_overdue", list, today), nil
}

// depreciationDue lists depreciation not posted through last month.
func depreciationDue(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	through := assets.MonthOf(Today()).Add(-1)
	due, err := assets.Due(ctx, q, through)
	if err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return nil, nil
	}
	total := money.Zero
	months := 0
	for _, d := range due {
		total = total.Add(d.Amount)
		months = max(months, d.Months)
	}
	end := through.End()
	return []app.Action{{Key: "depreciation_due:" + through.String(), Kind: "depreciation_due", Tone: "warning", Priority: 30,
		Count: len(due), Amount: &total, DueDate: &end,
		Title:  fmt.Sprintf("Penyusutan %d aset belum dicatat", len(due)),
		Detail: fmt.Sprintf("s.d. %s · %s", through.String(), rp(total)), Label: "Catat penyusutan",
		TitleEn:  fmt.Sprintf("Depreciation of %d %s not recorded", len(due), plural(len(due), "asset", "assets")),
		DetailEn: fmt.Sprintf("through %s · %s", through.String(), rpEn(total)), LabelEn: "Record depreciation",
		Entity: "fixed_asset", Path: "/assets/depreciation", Module: tenancy.ModAssets}}, nil
}

// mappingsMissing lists account mapping keys with no usable account.
func mappingsMissing(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `SELECT m.key FROM account_mappings m JOIN accounts a ON a.id = m.account_id
		WHERE m.business_id = $1 AND NOT a.is_archived AND NOT a.is_header`, b.ID)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return nil, err
		}
		ok[k] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var missing, missingEn []string
	for _, k := range ledger.MappingKeys {
		if k.Key == "employee_payable" {
			continue // package reimbursements sets it up on first use
		}
		if !ok[k.Key] {
			missing = append(missing, k.Label)
			missingEn = append(missingEn, k.LabelEn)
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	detail, detailEn := missing[0], missingEn[0]
	if len(missing) > 1 {
		detail += fmt.Sprintf(" dan %d lainnya", len(missing)-1)
		detailEn += fmt.Sprintf(" and %d more", len(missing)-1)
	}
	return []app.Action{{Key: "mappings_missing", Kind: "mappings_missing", Tone: "warning", Priority: 30, Count: len(missing),
		Title: fmt.Sprintf("%d pemetaan akun belum diatur", len(missing)), Detail: detail, Label: "Atur akun",
		TitleEn: fmt.Sprintf("%d account %s not set", len(missing), plural(len(missing), "mapping", "mappings")), DetailEn: detailEn, LabelEn: "Set accounts",
		Path: "/settings/account-mapping", Module: tenancy.ModLedger}}, nil
}

var idMonths = []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

// closeMonth reminds to lock last month once it has entries after the lock date.
func closeMonth(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	today := Today()
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	lastEnd := first.AddDate(0, 0, -1)
	var lock *time.Time
	if err := q.QueryRow(ctx, `SELECT lock_date FROM businesses WHERE id = $1`, b.ID).Scan(&lock); err != nil {
		return nil, err
	}
	if lock != nil && !lock.Before(lastEnd) {
		return nil, nil
	}
	var any bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE business_id = $1 AND date <= $2 AND ($3::date IS NULL OR date > $3))`,
		b.ID, lastEnd, lock).Scan(&any); err != nil {
		return nil, err
	}
	if !any {
		return nil, nil
	}
	month := idMonths[lastEnd.Month()] + " " + fmt.Sprint(lastEnd.Year())
	return []app.Action{{Key: "close_month:" + lastEnd.Format("2006-01"), Kind: "close_month", Tone: "neutral", Priority: 50, DueDate: &lastEnd,
		Title: "Tutup buku " + month, Detail: "Cocokkan bank, catat penyusutan, lalu kunci periode", Label: "Tutup buku",
		TitleEn: "Close the books for " + lastEnd.Format("January 2006"), DetailEn: "Match the bank, record depreciation, then lock the period", LabelEn: "Close the books",
		Path: "/settings/lock-date", Module: tenancy.ModLedger}}, nil
}
