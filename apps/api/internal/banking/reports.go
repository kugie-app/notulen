package banking

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func tr(lang, id, en string) string {
	if lang == "en" {
		return en
	}
	return id
}

// AccountStatement is the movements report (mutasi) of a cash/bank account:
// opening balance, every line in [from, to] with money in, money out and a
// running balance, and the closing balance.
func AccountStatement(ctx context.Context, q dbx.Querier, accountID uuid.UUID, from, to time.Time, lang string) (*export.Report, error) {
	b := tenancy.From(ctx)
	a, err := checkAccount(ctx, q, accountID, "account_id", "cash_bank", "credit_card")
	if err != nil {
		return nil, err
	}
	opening, lines, err := ledger.AccountLedger(ctx, q, b.ID, accountID, from, to)
	if err != nil {
		return nil, err
	}
	title := tr(lang, "Mutasi rekening", "Account statement") + " " + a.Code + " " + a.Name
	rep := &export.Report{Kind: "bank_statement", Title: title, Business: b.Name, Lang: lang, Landscape: true,
		Period:   from.Format(datex.Layout) + " – " + to.Format(datex.Layout),
		FileName: "Mutasi_" + a.Code + "_" + to.Format(datex.Layout),
		Columns: []export.Column{
			{Key: "date", Label: tr(lang, "Tanggal", "Date"), Type: export.Date},
			{Key: "number", Label: tr(lang, "Nomor", "Number"), Type: export.Text, Width: 1.6},
			{Key: "source", Label: tr(lang, "Sumber", "Source"), Type: export.Text, Width: 1.6},
			{Key: "description", Label: tr(lang, "Keterangan", "Description"), Type: export.Text},
			{Key: "in", Label: tr(lang, "Masuk", "In"), Type: export.Money},
			{Key: "out", Label: tr(lang, "Keluar", "Out"), Type: export.Money},
			{Key: "balance", Label: tr(lang, "Saldo", "Balance"), Type: export.Money},
		},
		Meta: map[string]any{"account_id": accountID, "opening_balance": opening},
	}
	rep.Add(export.Row{Kind: export.KindLine, Bold: true, Values: []any{from, nil, nil, tr(lang, "Saldo awal", "Opening balance"), nil, nil, opening}})
	tin, tout := decimal.Zero, decimal.Zero
	bal := opening
	for _, l := range lines {
		desc := l.Description
		if desc == "" {
			desc = l.Memo
		}
		bal = l.Balance
		tin, tout = tin.Add(l.Debit), tout.Add(l.Credit)
		number := l.SourceNumber
		if number == "" {
			number = l.Number
		}
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{l.Date, number, l.SourceType, desc, l.Debit, l.Credit, l.Balance}})
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{to, nil, nil, tr(lang, "Saldo akhir", "Closing balance"), tin, tout, bal}}}
	return rep, nil
}

// ReconciliationReport summarises a session: statement balance, cleared
// balance, difference, and the uncleared book lines up to the end date.
func ReconciliationReport(ctx context.Context, q dbx.Querier, id uuid.UUID, lang string) (*export.Report, error) {
	b := tenancy.From(ctx)
	v, err := load(ctx, q, id)
	if err != nil {
		return nil, err
	}
	a, err := checkAccount(ctx, q, v.AccountID, "account_id")
	if err != nil {
		return nil, err
	}
	// Uncleared lines up to the end date (also for completed sessions).
	unc, err := scanCandidates(ctx, q, liveLinesSQL+`
		AND e.date <= $3 AND NOT EXISTS (SELECT 1 FROM bank_reconciliation_lines rl WHERE rl.journal_line_id = l.id)
		ORDER BY e.date, e.number`, b.ID, v.AccountID, v.StatementEndDate)
	if err != nil {
		return nil, err
	}
	rep := &export.Report{Kind: "bank_reconciliation", Title: tr(lang, "Rekonsiliasi bank", "Bank reconciliation") + " " + a.Code + " " + a.Name,
		Business: b.Name, Lang: lang, Period: tr(lang, "Per ", "As of ") + v.StatementEndDate.Format(datex.Layout),
		FileName: "Rekonsiliasi_" + a.Code + "_" + v.StatementEndDate.Format(datex.Layout),
		Columns: []export.Column{
			{Key: "date", Label: tr(lang, "Tanggal", "Date"), Type: export.Date},
			{Key: "number", Label: tr(lang, "Nomor", "Number"), Type: export.Text, Width: 1.6},
			{Key: "description", Label: tr(lang, "Keterangan", "Description"), Type: export.Text},
			{Key: "amount", Label: tr(lang, "Jumlah", "Amount"), Type: export.Money},
		},
		Meta: map[string]any{"status": v.Status, "difference": v.Difference},
	}
	sum := func(label string, d decimal.Decimal) {
		rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{nil, nil, label, d}})
	}
	sum(tr(lang, "Saldo menurut rekening koran", "Balance per bank statement"), v.StatementEndBalance)
	sum(tr(lang, "Saldo yang sudah dicocokkan", "Cleared balance"), v.ClearedBalance)
	sum(tr(lang, "Selisih", "Difference"), v.Difference)
	sum(tr(lang, "Saldo menurut buku", "Balance per books"), v.BookBalance)
	rep.Add(export.Row{Kind: export.KindBlank, Values: []any{nil, nil, nil, nil}})
	rep.Add(export.Row{Kind: export.KindSection, Bold: true, Values: []any{nil, nil, tr(lang, "Transaksi buku belum muncul di rekening koran", "Book transactions not yet on the statement"), nil}})
	total := decimal.Zero
	for _, c := range unc {
		n := c.SourceNumber
		if n == "" {
			n = c.Number
		}
		desc := c.Description
		if desc == "" {
			desc = c.Memo
		}
		total = total.Add(c.Amount)
		rep.Add(export.Row{Kind: export.KindLine, Indent: 1, Values: []any{c.Date, n, desc, c.Amount}})
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{nil, nil, fmt.Sprintf(tr(lang, "Total belum dicocokkan (%d)", "Total uncleared (%d)"), len(unc)), total}}}
	return rep, nil
}

// unmatchedSource is the "Perlu tindakan" source for statement lines waiting
// to be matched, one action per bank account.
func unmatchedSource(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `
		SELECT s.account_id, a.code, a.name, count(*), COALESCE(sum(abs(s.amount)), 0), min(s.date)
		FROM bank_statement_lines s JOIN accounts a ON a.id = s.account_id
		WHERE s.business_id = $1 AND s.status = 'unmatched'
		GROUP BY s.account_id, a.code, a.name ORDER BY a.code`, b.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Action
	for rows.Next() {
		var id uuid.UUID
		var code, name string
		var n int
		var amt decimal.Decimal
		var oldest time.Time
		if err := rows.Scan(&id, &code, &name, &n, &amt, &oldest); err != nil {
			return nil, err
		}
		out = append(out, app.Action{
			Key: "bank_unmatched:" + id.String(), Kind: "bank_unmatched", Tone: "warning", Priority: 20, Count: n, Amount: &amt, DueDate: &oldest,
			Title:    fmt.Sprintf("%d mutasi %s belum dicocokkan", n, name),
			Detail:   "Total Rp " + export.FormatAmount(amt, 0, "id") + " sejak " + oldest.Format("02/01/2006"),
			TitleEn:  fmt.Sprintf("%d unmatched %s lines", n, name),
			DetailEn: "Total Rp " + export.FormatAmount(amt, 0, "en") + " since " + oldest.Format("02/01/2006"),
			Label:    "Cocokkan", LabelEn: "Match", Entity: "account", EntityID: &id, Path: "/bank/" + id.String() + "/reconcile", Module: tenancy.ModBank,
		})
	}
	return out, rows.Err()
}

// giroDueSource lists held giros due within 3 days or overdue.
func giroDueSource(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	var n int
	var amt decimal.Decimal
	var due *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0), min(due_date) FROM giro_receivables
		WHERE business_id = $1 AND status = 'held' AND due_date <= $2`, b.ID, today.AddDate(0, 0, 3)).Scan(&n, &amt, &due); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	tone := "warning"
	if due != nil && due.Before(today) {
		tone = "negative"
	}
	return []app.Action{{Key: "giro_due", Kind: "giro_due", Tone: tone, Priority: 15, Count: n, Amount: &amt, DueDate: due,
		Title: fmt.Sprintf("%d giro jatuh tempo", n), Detail: "Total Rp " + export.FormatAmount(amt, 0, "id"), Label: "Cairkan",
		TitleEn: fmt.Sprintf("%d %s due", n, map[bool]string{true: "giro", false: "giros"}[n == 1]), DetailEn: "Total Rp " + export.FormatAmount(amt, 0, "en"), LabelEn: "Clear",
		Entity: "giro", Path: "/bank/giros", Module: tenancy.ModBank}}, nil
}
