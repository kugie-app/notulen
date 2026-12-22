package banking

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

type fx struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	b    tenancy.Business
}

func setup(t *testing.T) *fx {
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	return &fx{t, pool, ctx, b}
}

func (f *fx) acct(code string) uuid.UUID { return testutil.Account(f.t, f.pool, f.b.ID, code) }
func (f *fx) bal(code string) string     { return testutil.Balance(f.t, f.pool, f.b.ID, f.acct(code)) }
func (f *fx) tx(fn func(tx pgx.Tx) error) error {
	return dbx.WithTx(f.ctx, f.pool, fn)
}
func (f *fx) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}
func (f *fx) assertBalancedBooks() {
	f.t.Helper()
	var s string
	f.must(f.pool.QueryRow(f.ctx, `SELECT COALESCE(sum(debit - credit), 0)::numeric(20,2)::text FROM journal_lines WHERE business_id = $1`, f.b.ID).Scan(&s))
	if s != "0.00" {
		f.t.Fatalf("trial balance does not net to zero: %s", s)
	}
}

func day(s string) datex.Date      { d, _ := datex.Parse(s); return d }
func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }
func isCode(err error, c string) bool {
	var he *httpjson.Error
	return errors.As(err, &he) && he.Code == c
}

// bankLine returns the bank-side journal line of a document.
func (f *fx) bankLine(sourceType string, sourceID uuid.UUID, account uuid.UUID) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	f.must(f.pool.QueryRow(f.ctx, `SELECT l.id FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.business_id = $1 AND e.source_type = $2 AND e.source_id = $3 AND e.reversed_by IS NULL AND e.reversal_of IS NULL AND l.account_id = $4
		ORDER BY l.line_no LIMIT 1`, f.b.ID, sourceType, sourceID, account).Scan(&id))
	return id
}

func TestTransferWithFee(t *testing.T) {
	f := setup(t)
	var tr sqlc.BankTransfer
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		tr, err = SaveTransfer(f.ctx, tx, nil, TransferInput{Date: day("2026-12-03"), FromAccountID: f.acct("1-1101"), ToAccountID: f.acct("1-1001"),
			Amount: dec("1000000"), Fee: dec("6500"), Memo: "Tarik kas"})
		return err
	}))
	if tr.Number != "TRF/2026/12/0001" {
		t.Fatalf("number %s", tr.Number)
	}
	if f.bal("1-1101") != "-1006500.00" || f.bal("1-1001") != "1000000.00" || f.bal("8-1000") != "6500.00" {
		t.Fatalf("balances bank %s cash %s fee %s", f.bal("1-1101"), f.bal("1-1001"), f.bal("8-1000"))
	}
	// Edit reposts; void reverses.
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		_, err = SaveTransfer(f.ctx, tx, &tr.ID, TransferInput{Date: day("2026-12-03"), FromAccountID: f.acct("1-1101"), ToAccountID: f.acct("1-1001"), Amount: dec("2000000")})
		return err
	}))
	if f.bal("1-1101") != "-2000000.00" || f.bal("8-1000") != "0.00" {
		t.Fatalf("after edit bank %s", f.bal("1-1101"))
	}
	f.must(f.tx(func(tx pgx.Tx) error { return VoidTransfer(f.ctx, tx, tr.ID) }))
	if f.bal("1-1101") != "0.00" || f.bal("1-1001") != "0.00" {
		t.Fatal("void")
	}
	err := f.tx(func(tx pgx.Tx) error {
		_, err := SaveTransfer(f.ctx, tx, nil, TransferInput{Date: day("2026-12-03"), FromAccountID: f.acct("1-1101"), ToAccountID: f.acct("1-1101"), Amount: dec("1")})
		return err
	})
	if !isCode(err, "invalid") {
		t.Fatalf("same account: %v", err)
	}
	f.assertBalancedBooks()
}

func TestReceiveSpendAndGiro(t *testing.T) {
	f := setup(t)
	var cust uuid.UUID
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO contacts (business_id, code, name, is_customer) VALUES ($1, 'C-1', 'PT Pelanggan', true) RETURNING id`, f.b.ID).Scan(&cust))
	var rcv, spend TxView
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		rcv, err = SaveTransaction(f.ctx, tx, nil, TxInput{Kind: "receive", Date: day("2026-12-04"), AccountID: f.acct("1-1101"),
			Lines: []TxLineInput{{AccountID: f.acct("3-1000"), Amount: dec("5000000"), Description: "Setoran modal"}, {AccountID: f.acct("7-1000"), Amount: dec("1500")}}})
		if err != nil {
			return err
		}
		spend, err = SaveTransaction(f.ctx, tx, nil, TxInput{Kind: "spend", Date: day("2026-12-05"), AccountID: f.acct("1-1101"),
			Lines: []TxLineInput{{AccountID: f.acct("6-1005"), Amount: dec("250000")}}})
		return err
	}))
	if rcv.Number != "BKM/2026/12/0001" || spend.Number != "BKK/2026/12/0001" || !rcv.Total.Equal(dec("5001500")) {
		t.Fatalf("numbers %s %s total %s", rcv.Number, spend.Number, rcv.Total)
	}
	if f.bal("1-1101") != "4751500.00" || f.bal("3-1000") != "-5000000.00" || f.bal("6-1005") != "250000.00" {
		t.Fatalf("bank %s", f.bal("1-1101"))
	}
	// Giro: received against AR, then cleared into the bank.
	var g sqlc.GiroReceivable
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		g, err = ReceiveGiro(f.ctx, tx, GiroInput{GiroNumber: "BG 123456", BankName: "Bank Contoh", ContactID: &cust, Amount: dec("3000000"),
			ReceivedDate: day("2026-12-06"), DueDate: day("2026-12-20")})
		return err
	}))
	if f.bal("1-1202") != "3000000.00" || f.bal("1-1200") != "-3000000.00" {
		t.Fatalf("giro held %s", f.bal("1-1202"))
	}
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		g, err = ClearGiro(f.ctx, tx, g.ID, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), f.acct("1-1101"))
		return err
	}))
	if g.Status != "cleared" || f.bal("1-1202") != "0.00" || f.bal("1-1101") != "7751500.00" {
		t.Fatalf("giro cleared %s bank %s", g.Status, f.bal("1-1101"))
	}
	f.must(f.tx(func(tx pgx.Tx) (err error) { g, err = UnclearGiro(f.ctx, tx, g.ID); return err }))
	f.must(f.tx(func(tx pgx.Tx) (err error) { g, err = BounceGiro(f.ctx, tx, g.ID, "bounced"); return err }))
	if g.Status != "bounced" || f.bal("1-1200") != "0.00" || f.bal("1-1202") != "0.00" {
		t.Fatalf("bounced: ar %s", f.bal("1-1200"))
	}
	f.must(f.tx(func(tx pgx.Tx) error { return VoidTransaction(f.ctx, tx, spend.ID) }))
	if f.bal("6-1005") != "0.00" {
		t.Fatal("void spend")
	}
	f.assertBalancedBooks()
}

func (f *fx) importFile(name string) ImportResult {
	f.t.Helper()
	data, err := os.ReadFile("statement/testdata/" + name)
	f.must(err)
	var res ImportResult
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		res, err = Import(f.ctx, tx, ImportInput{AccountID: f.acct("1-1101"), FileName: name, Data: data, Format: "auto"})
		return err
	}))
	return res
}

func (f *fx) lines(status string) []LineView {
	f.t.Helper()
	out, err := ListLines(f.ctx, f.pool, LineFilter{AccountID: f.acct("1-1101"), Status: status})
	f.must(err)
	return out
}

func TestImportDedupeMatchCreateReconcile(t *testing.T) {
	f := setup(t)
	bank := f.acct("1-1101")
	// Opening balance 50.000.000 on 30 Nov.
	f.must(f.tx(func(tx pgx.Tx) error {
		_, err := ledger.Post(f.ctx, tx, ledger.Entry{Date: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), SourceType: "opening_balance",
			Lines: []ledger.Line{ledger.Dr(bank, dec("50000000"), "Saldo awal"), ledger.Cr(f.acct("3-9000"), dec("50000000"), "Saldo awal")}})
		return err
	}))

	res := f.importFile("bca.csv")
	if res.Format != "bca" || res.RowsImported != 5 || res.RowsDuplicate != 0 {
		t.Fatalf("import %+v", res)
	}
	// Re-import: everything is a duplicate.
	res = f.importFile("bca.csv")
	if res.RowsImported != 0 || res.RowsDuplicate != 5 {
		t.Fatalf("re-import %+v", res)
	}
	lines := f.lines("unmatched")
	if len(lines) != 5 {
		t.Fatalf("lines %d", len(lines))
	}
	in, rent, fee1, fee2, interest := lines[0], lines[1], lines[2], lines[3], lines[4]

	// A receipt recorded in the books two days later is suggested for the 15.8M line.
	var rcv TxView
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		rcv, err = SaveTransaction(f.ctx, tx, nil, TxInput{Kind: "receive", Date: day("2026-12-02"), AccountID: bank,
			Lines: []TxLineInput{{AccountID: f.acct("1-1200"), Amount: dec("15800000")}}})
		return err
	}))
	sugg, err := Suggest(f.ctx, f.pool, in.ID)
	f.must(err)
	if len(sugg) == 0 || sugg[0].Kind != "match" || sugg[0].Candidate.SourceID == nil || *sugg[0].Candidate.SourceID != rcv.ID || sugg[0].Score != 80 {
		t.Fatalf("suggestions %+v", sugg)
	}
	// Nothing for the rent line (no book entry, no rule).
	if s, _ := Suggest(f.ctx, f.pool, rent.ID); len(s) != 0 {
		t.Fatalf("rent suggestions %+v", s)
	}
	// Accept.
	f.must(f.tx(func(tx pgx.Tx) error {
		return Match(f.ctx, tx, []uuid.UUID{in.ID}, []uuid.UUID{sugg[0].Candidate.JournalLineID})
	}))
	if err := f.tx(func(tx pgx.Tx) error {
		return Match(f.ctx, tx, []uuid.UUID{in.ID}, []uuid.UUID{sugg[0].Candidate.JournalLineID})
	}); !isCode(err, "line_not_unmatched") {
		t.Fatalf("double match: %v", err)
	}

	// Create from statement: the rent line becomes a spend transaction.
	var v LineView
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		v, err = CreateFromLine(f.ctx, tx, rent.ID, CreateInput{AccountID: ptr(f.acct("6-1001"))})
		return err
	}))
	if v.Status != "created" || v.CreatedSourceType != SourceSpend || len(v.Matches) != 1 || !v.Matches[0].Amount.Equal(dec("-7500000")) {
		t.Fatalf("created %+v", v)
	}
	if f.bal("6-1001") != "7500000.00" {
		t.Fatalf("rent %s", f.bal("6-1001"))
	}

	// Rule: BIAYA ADM -> bank charges, suggested for both fee lines.
	var rule sqlc.BankRule
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		rule, err = SaveRule(f.ctx, tx, nil, RuleInput{Contains: "biaya adm", Direction: "out", TargetAccountID: f.acct("8-1000")})
		return err
	}))
	s, _ := Suggest(f.ctx, f.pool, fee1.ID)
	if len(s) != 1 || s[0].Kind != "rule" || s[0].Rule.ID != rule.ID {
		t.Fatalf("rule suggestion %+v", s)
	}
	// Many-to-one: both fee lines match one 20.000 book entry.
	var fees TxView
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		fees, err = SaveTransaction(f.ctx, tx, nil, TxInput{Kind: "spend", Date: day("2026-12-05"), AccountID: bank,
			Lines: []TxLineInput{{AccountID: f.acct("8-1000"), Amount: dec("20000")}}})
		return err
	}))
	feeLine := f.bankLine(SourceSpend, fees.ID, bank)
	if err := f.tx(func(tx pgx.Tx) error { return Match(f.ctx, tx, []uuid.UUID{fee1.ID}, []uuid.UUID{feeLine}) }); !isCode(err, "invalid") {
		t.Fatalf("amount mismatch: %v", err)
	}
	f.must(f.tx(func(tx pgx.Tx) error { return Match(f.ctx, tx, []uuid.UUID{fee1.ID, fee2.ID}, []uuid.UUID{feeLine}) }))

	// Interest through a rule-less create to interest income.
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		_, err = CreateFromLine(f.ctx, tx, interest.ID, CreateInput{AccountID: ptr(f.acct("7-1000"))})
		return err
	}))
	if n := len(f.lines("unmatched")); n != 0 {
		t.Fatalf("unmatched left %d", n)
	}

	// Reconcile to the statement closing balance.
	var rec ReconcileView
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		rec, err = StartReconciliation(f.ctx, tx, ReconcileInput{AccountID: bank, StatementEndDate: day("2026-12-31"), StatementEndBalance: dec("58292345.67")})
		return err
	}))
	// The opening balance isn't on this statement's lines: difference is 50M until ticked.
	if !rec.Difference.Equal(dec("50000000")) {
		t.Fatalf("difference before opening %s (cleared %s)", rec.Difference, rec.ClearedBalance)
	}
	var opening uuid.UUID
	for _, l := range rec.Lines {
		if l.SourceType == "opening_balance" {
			opening = l.JournalLineID
		}
	}
	f.must(f.tx(func(tx pgx.Tx) (err error) {
		rec, err = UpdateReconciliation(f.ctx, tx, rec.ID, []uuid.UUID{opening}, nil, nil)
		return err
	}))
	if !rec.Difference.IsZero() || !rec.ClearedBalance.Equal(dec("58292345.67")) || !rec.BookBalance.Equal(dec("58292345.67")) {
		t.Fatalf("difference %s cleared %s book %s", rec.Difference, rec.ClearedBalance, rec.BookBalance)
	}
	f.must(f.tx(func(tx pgx.Tx) (err error) { rec, err = CompleteReconciliation(f.ctx, tx, rec.ID); return err }))
	if rec.Status != "completed" {
		t.Fatal("not completed")
	}
	rep, err := ReconciliationReport(f.ctx, f.pool, rec.ID, "id")
	f.must(err)
	if len(rep.Rows) < 4 {
		t.Fatalf("report rows %d", len(rep.Rows))
	}

	// Cleared lines can't be unmatched or their documents voided.
	if err := f.tx(func(tx pgx.Tx) error { return Unmatch(f.ctx, tx, in.ID) }); !isCode(err, "reconciled") {
		t.Fatalf("unmatch reconciled: %v", err)
	}
	if err := f.tx(func(tx pgx.Tx) error { return VoidTransaction(f.ctx, tx, rcv.ID) }); !isCode(err, "reconciled") {
		t.Fatalf("void reconciled: %v", err)
	}
	// Unreconcile, then unmatch the fee group: both lines go back to unmatched.
	f.must(f.tx(func(tx pgx.Tx) error { return UndoReconciliation(f.ctx, tx, rec.ID) }))
	f.must(f.tx(func(tx pgx.Tx) error { return Unmatch(f.ctx, tx, fee1.ID) }))
	if n := len(f.lines("unmatched")); n != 2 {
		t.Fatalf("after unmatch %d unmatched", n)
	}
	// Voiding a created document frees its statement line.
	f.must(f.tx(func(tx pgx.Tx) error { return VoidTransaction(f.ctx, tx, *v.CreatedSourceID) }))
	if n := len(f.lines("unmatched")); n != 3 {
		t.Fatalf("after void %d unmatched", n)
	}
	// Ignore and unignore.
	f.must(f.tx(func(tx pgx.Tx) error { _, err := SetIgnored(f.ctx, tx, rent.ID, true); return err }))
	if n := len(f.lines("ignored")); n != 1 {
		t.Fatal("ignored")
	}

	// Account statement (mutasi) with running balance.
	st, err := AccountStatement(f.ctx, f.pool, bank, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "id")
	f.must(err)
	if !st.Rows[0].Values[6].(decimal.Decimal).Equal(dec("50000000")) {
		t.Fatalf("opening %v", st.Rows[0].Values)
	}
	f.assertBalancedBooks()
}

func TestSuggestByReference(t *testing.T) {
	l := sqlc.BankStatementLine{AccountID: uuid.New(), Date: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Amount: dec("1100000"),
		Description: "TRSF E-BANKING CR INV 2026 11 0021 PT KOPI"}
	far := Candidate{JournalLineID: uuid.New(), Date: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Amount: dec("1100000"), SourceNumber: "INV/2026/11/0021"}
	other := Candidate{JournalLineID: uuid.New(), Date: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Amount: dec("1100000"), SourceNumber: "INV/2026/11/0022"}
	near := Candidate{JournalLineID: uuid.New(), Date: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), Amount: dec("1100000")}
	wrong := Candidate{JournalLineID: uuid.New(), Date: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Amount: dec("1100001")}
	s := suggest(l, []Candidate{far, other, near, wrong}, nil, nil)
	if len(s) != 2 || s[0].Candidate.JournalLineID != near.JournalLineID || s[1].Candidate.JournalLineID != far.JournalLineID || s[1].Reason != "reference" {
		t.Fatalf("%+v", s)
	}
}

func ptr[T any](v T) *T { return &v }

func TestMCPTools(t *testing.T) {
	f := setup(t)
	f.importFile("bni.csv")
	d := &app.Deps{Pool: f.pool}
	var tool = func(name string) app.MCPTool {
		for _, x := range app.MCPTools() {
			if x.Name == name {
				return x
			}
		}
		t.Fatalf("no tool %s", name)
		return app.MCPTool{}
	}
	out, err := tool("list_unreconciled").Call(f.ctx, d, []byte(`{"account_code":"1-1101"}`))
	f.must(err)
	accts := out.(map[string]any)["accounts"]
	b, _ := json.Marshal(accts)
	var parsed []struct {
		Lines []struct {
			ID     string `json:"id"`
			Amount string `json:"amount"`
		} `json:"lines"`
	}
	f.must(json.Unmarshal(b, &parsed))
	if len(parsed) != 1 || len(parsed[0].Lines) != 2 {
		t.Fatalf("list_unreconciled %s", b)
	}
	_, err = tool("categorize_statement_line").Call(f.ctx, d, []byte(`{"line_id":"`+parsed[0].Lines[1].ID+`","action":"create","account_code":"6-1005"}`))
	f.must(err)
	_, err = tool("categorize_statement_line").Call(f.ctx, d, []byte(`{"line_id":"`+parsed[0].Lines[0].ID+`","action":"ignore"}`))
	f.must(err)
	if f.bal("6-1005") != "275000.00" || len(f.lines("unmatched")) != 0 {
		t.Fatalf("categorize: atk %s", f.bal("6-1005"))
	}
}
