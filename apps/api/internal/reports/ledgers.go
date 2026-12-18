package reports

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
)

// ---- trial balance ----

// TrialBalanceOptions configures TrialBalance.
type TrialBalanceOptions struct {
	From, To time.Time
	ShowZero bool
	Lang     string
}

// TrialBalance builds the trial balance (neraca saldo): per account the
// opening balance before From, the debits and credits in [From, To] and the
// closing balance, each balance shown on its debit or credit side. Every
// entry is included, year-end closes too. Meta "balanced" is true when the
// debit and credit totals agree in all three column pairs.
func TrialBalance(ctx context.Context, q dbx.Querier, o TrialBalanceOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	type sums struct{ open, debit, credit decimal.Decimal }
	rows, err := q.Query(ctx, `
		SELECT l.account_id,
		       COALESCE(sum(l.debit - l.credit) FILTER (WHERE e.date < $2), 0),
		       COALESCE(sum(l.debit)  FILTER (WHERE e.date >= $2), 0),
		       COALESCE(sum(l.credit) FILTER (WHERE e.date >= $2), 0)
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND e.business_id = $1 AND e.date <= $3
		GROUP BY l.account_id`, e.biz.ID, o.From, o.To)
	if err != nil {
		return nil, err
	}
	data := map[uuid.UUID]sums{}
	for rows.Next() {
		var id uuid.UUID
		var s sums
		if err := rows.Scan(&id, &s.open, &s.debit, &s.credit); err != nil {
			rows.Close()
			return nil, err
		}
		data[id] = s
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rep := e.newReport("trial_balance", rangePeriod(e.lang, o.From, o.To), fileRange(o.From, o.To))
	rep.Landscape = true
	rep.Columns = []export.Column{
		{Key: "code", Label: e.t("col_code"), Type: export.Text, Width: 0.9},
		{Key: "account", Label: e.t("col_account"), Type: export.Text, Width: 3},
		{Key: "opening_debit", Label: e.t("col_open_debit"), Type: export.Money},
		{Key: "opening_credit", Label: e.t("col_open_credit"), Type: export.Money},
		{Key: "debit", Label: e.t("col_move_debit"), Type: export.Money},
		{Key: "credit", Label: e.t("col_move_credit"), Type: export.Money},
		{Key: "closing_debit", Label: e.t("col_close_debit"), Type: export.Money},
		{Key: "closing_credit", Label: e.t("col_close_credit"), Type: export.Money},
	}
	split := func(v decimal.Decimal) (decimal.Decimal, decimal.Decimal) {
		if v.IsNegative() {
			return decimal.Zero, v.Neg()
		}
		return v, decimal.Zero
	}
	tot := zeros(6)
	for _, a := range e.accounts {
		s, ok := data[a.ID]
		if !ok && (!o.ShowZero || a.IsHeader || a.IsArchived) {
			continue
		}
		if !ok {
			s = sums{decimal.Zero, decimal.Zero, decimal.Zero}
		}
		closing := s.open.Add(s.debit).Sub(s.credit)
		od, oc := split(s.open)
		cd, cc := split(closing)
		v := []decimal.Decimal{od, oc, s.debit, s.credit, cd, cc}
		if allZero(v) && !o.ShowZero {
			continue
		}
		addInto(tot, v)
		row := export.Row{Kind: export.KindAccount, AccountID: idPtr(a.ID), Values: []any{a.Code, e.accountName(a)}}
		for _, x := range v {
			row.Values = append(row.Values, x)
		}
		rep.Add(row)
	}
	total := export.Row{Kind: export.KindTotal, Bold: true, Values: []any{"", e.t("col_total")}}
	for _, x := range tot {
		total.Values = append(total.Values, x)
	}
	rep.Totals = []export.Row{total}
	rep.Meta["totals"] = map[string]string{
		"opening_debit": tot[0].StringFixed(2), "opening_credit": tot[1].StringFixed(2),
		"debit": tot[2].StringFixed(2), "credit": tot[3].StringFixed(2),
		"closing_debit": tot[4].StringFixed(2), "closing_credit": tot[5].StringFixed(2),
	}
	rep.Meta["balanced"] = tot[0].Equal(tot[1]) && tot[2].Equal(tot[3]) && tot[4].Equal(tot[5])
	return rep, nil
}

func (h *handlers) trialBalance(w http.ResponseWriter, r *http.Request) error {
	from, to, err := parseRange(r)
	if err != nil {
		return err
	}
	rep, err := TrialBalance(r.Context(), h.d.Pool, TrialBalanceOptions{From: from, To: to, ShowZero: r.URL.Query().Get("show_zero") == "1", Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// ---- general ledger ----

// maxLines caps the lines of one general ledger or journal report.
const maxLines = 50000

// GeneralLedgerOptions configures GeneralLedger.
type GeneralLedgerOptions struct {
	From, To time.Time
	// AccountIDs limits the report; empty means every account with activity.
	AccountIDs []uuid.UUID
	Lang       string
}

// GLAccount is one account's section of the general ledger, in the
// account's normal direction.
type GLAccount struct {
	AccountID uuid.UUID       `json:"account_id"`
	Opening   decimal.Decimal `json:"opening"`
	Debit     decimal.Decimal `json:"debit"`
	Credit    decimal.Decimal `json:"credit"`
	Closing   decimal.Decimal `json:"closing"`
}

// GeneralLedger builds the general ledger (buku besar): for each account its
// opening balance, every line in the range with a running balance and the
// closing balance. Balances are in the account's normal direction (a cash
// account is debit-positive, a revenue account credit-positive). Meta
// "accounts" carries opening/closing per account.
func GeneralLedger(ctx context.Context, q dbx.Querier, o GeneralLedgerOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	filter := map[uuid.UUID]bool{}
	for _, id := range o.AccountIDs {
		if _, ok := e.byID[id]; !ok {
			return nil, httpjson.Invalid(map[string]string{"account_id": "not_found"})
		}
		filter[id] = true
	}
	open, err := netByAccount(ctx, q, e.biz.ID, []Span{{To: o.From.AddDate(0, 0, -1)}}, false)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	if len(filter) > 0 {
		ids = o.AccountIDs
	}
	rows, err := q.Query(ctx, `
		SELECT l.account_id, e.date, e.number, e.source_type, e.source_number, e.memo, l.description, l.debit, l.credit
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND e.business_id = $1 AND e.date BETWEEN $2 AND $3
		  AND ($4::uuid[] IS NULL OR l.account_id = ANY($4))
		ORDER BY e.date, e.created_at, e.number, l.line_no
		LIMIT $5`, e.biz.ID, o.From, o.To, ids, maxLines+1)
	if err != nil {
		return nil, err
	}
	type line struct {
		date                               time.Time
		number, src, srcNumber, memo, desc string
		debit, credit                      decimal.Decimal
	}
	lines := map[uuid.UUID][]line{}
	count := 0
	for rows.Next() {
		var id uuid.UUID
		var l line
		if err := rows.Scan(&id, &l.date, &l.number, &l.src, &l.srcNumber, &l.memo, &l.desc, &l.debit, &l.credit); err != nil {
			rows.Close()
			return nil, err
		}
		lines[id] = append(lines[id], l)
		count++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if count > maxLines {
		return nil, httpjson.Invalid(map[string]string{"to": "too_many_lines"})
	}

	rep := e.newReport("general_ledger", rangePeriod(e.lang, o.From, o.To), fileRange(o.From, o.To))
	rep.Landscape = true
	rep.Columns = []export.Column{
		{Key: "date", Label: e.t("col_date"), Type: export.Date},
		{Key: "number", Label: e.t("col_number"), Type: export.Text, Width: 1.3},
		{Key: "source", Label: e.t("col_source"), Type: export.Text, Width: 1.8},
		{Key: "description", Label: e.t("col_description"), Type: export.Text, Width: 3},
		{Key: "debit", Label: e.t("col_debit"), Type: export.Money},
		{Key: "credit", Label: e.t("col_credit"), Type: export.Money},
		{Key: "balance", Label: e.t("col_balance"), Type: export.Money},
	}
	var summary []GLAccount
	totalD, totalC := decimal.Zero, decimal.Zero
	for _, a := range e.accounts {
		if len(filter) > 0 && !filter[a.ID] {
			continue
		}
		opening := natural(a.Category, open[0][a.ID])
		ls := lines[a.ID]
		if len(ls) == 0 && opening.IsZero() && len(filter) == 0 {
			continue
		}
		normalDebit := natural(a.Category, decimal.NewFromInt(1)).IsPositive()
		rep.Add(export.Row{Kind: export.KindGroup, Bold: true, AccountID: idPtr(a.ID), Values: []any{nil, a.Code, nil, e.accountName(a), nil, nil, nil}})
		rep.Add(export.Row{Kind: export.KindLine, Indent: 1, AccountID: idPtr(a.ID), Values: []any{o.From, nil, nil, e.t("opening_balance"), nil, nil, opening}})
		run := opening
		d, c := decimal.Zero, decimal.Zero
		for _, l := range ls {
			if normalDebit {
				run = run.Add(l.debit).Sub(l.credit)
			} else {
				run = run.Add(l.credit).Sub(l.debit)
			}
			d, c = d.Add(l.debit), c.Add(l.credit)
			desc := l.desc
			if desc == "" {
				desc = l.memo
			}
			src := sourceLabel(e.lang, l.src)
			if l.srcNumber != "" {
				src += " " + l.srcNumber
			}
			rep.Add(export.Row{Kind: export.KindLine, Indent: 1, AccountID: idPtr(a.ID), Values: []any{l.date, l.number, src, desc, l.debit, l.credit, run}})
		}
		rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, AccountID: idPtr(a.ID), Values: []any{o.To, nil, nil, e.t("closing_balance"), d, c, run}})
		totalD, totalC = totalD.Add(d), totalC.Add(c)
		summary = append(summary, GLAccount{AccountID: a.ID, Opening: opening, Debit: d, Credit: c, Closing: run})
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{nil, nil, nil, e.t("col_total"), totalD, totalC, nil}}}
	if summary == nil {
		summary = []GLAccount{}
	}
	rep.Meta["accounts"] = summary
	return rep, nil
}

func (h *handlers) generalLedger(w http.ResponseWriter, r *http.Request) error {
	from, to, err := parseRange(r)
	if err != nil {
		return err
	}
	ids, err := parseUUIDs(r, "account_id")
	if err != nil {
		return err
	}
	rep, err := GeneralLedger(r.Context(), h.d.Pool, GeneralLedgerOptions{From: from, To: to, AccountIDs: ids, Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

// ---- journal report ----

// JournalOptions configures Journal.
type JournalOptions struct {
	From, To time.Time
	// SourceTypes filters entries (manual, sales_invoice, ...); empty means all.
	SourceTypes []string
	Lang        string
}

// Journal builds the journal report (jurnal umum): every entry in the range
// with its lines, optionally only some source types. Totals of debit and
// credit are equal by construction.
func Journal(ctx context.Context, q dbx.Querier, o JournalOptions) (*export.Report, error) {
	e, err := loadEnv(ctx, q, o.Lang)
	if err != nil {
		return nil, err
	}
	var srcs []string
	if len(o.SourceTypes) > 0 {
		srcs = o.SourceTypes
	}
	rows, err := q.Query(ctx, `
		SELECT e.id, e.date, e.number, e.source_type, e.source_number, e.memo, l.account_id, l.description, l.debit, l.credit
		FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
		WHERE e.business_id = $1 AND e.date BETWEEN $2 AND $3
		  AND ($4::text[] IS NULL OR e.source_type = ANY($4))
		ORDER BY e.date, e.created_at, e.number, l.line_no
		LIMIT $5`, e.biz.ID, o.From, o.To, srcs, maxLines+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rep := e.newReport("journal", rangePeriod(e.lang, o.From, o.To), fileRange(o.From, o.To))
	rep.Landscape = true
	rep.Columns = []export.Column{
		{Key: "date", Label: e.t("col_date"), Type: export.Date},
		{Key: "number", Label: e.t("col_number"), Type: export.Text, Width: 1.3},
		{Key: "account", Label: e.t("col_account"), Type: export.Text, Width: 2.6},
		{Key: "description", Label: e.t("col_description"), Type: export.Text, Width: 2.6},
		{Key: "debit", Label: e.t("col_debit"), Type: export.Money},
		{Key: "credit", Label: e.t("col_credit"), Type: export.Money},
	}
	var last uuid.UUID
	totalD, totalC := decimal.Zero, decimal.Zero
	count, entries := 0, 0
	for rows.Next() {
		var (
			id, acct                     uuid.UUID
			date                         time.Time
			number, src, srcNo, memo, ds string
			debit, credit                decimal.Decimal
		)
		if err := rows.Scan(&id, &date, &number, &src, &srcNo, &memo, &acct, &ds, &debit, &credit); err != nil {
			return nil, err
		}
		count++
		if count > maxLines {
			return nil, httpjson.Invalid(map[string]string{"to": "too_many_lines"})
		}
		if id != last {
			last = id
			entries++
			head := sourceLabel(e.lang, src)
			if srcNo != "" {
				head += " " + srcNo
			}
			rep.Add(export.Row{Kind: export.KindGroup, Bold: true, Values: []any{date, number, head, memo, nil, nil}})
		}
		a := e.byID[acct]
		rep.Add(export.Row{Kind: export.KindLine, Indent: 1, AccountID: idPtr(acct), Values: []any{nil, nil, e.accountLabel(a), ds, debit, credit}})
		totalD, totalC = totalD.Add(debit), totalC.Add(credit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{nil, nil, e.t("col_total"), nil, totalD, totalC}}}
	rep.Meta["entries"] = entries
	rep.Meta["total_debit"] = totalD.StringFixed(2)
	rep.Meta["total_credit"] = totalC.StringFixed(2)
	return rep, nil
}

func (h *handlers) journal(w http.ResponseWriter, r *http.Request) error {
	from, to, err := parseRange(r)
	if err != nil {
		return err
	}
	var srcs []string
	for _, v := range r.URL.Query()["source_type"] {
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				srcs = append(srcs, s)
			}
		}
	}
	rep, err := Journal(r.Context(), h.d.Pool, JournalOptions{From: from, To: to, SourceTypes: srcs, Lang: queryLang(r)})
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}
