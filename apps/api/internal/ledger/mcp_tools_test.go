package ledger_test

import (
	"strings"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

func TestLedgerMCPWriteTools(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	d := &app.Deps{Pool: pool, Log: testutil.Logger()}
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	for _, n := range []string{"create_account", "update_account", "set_opening_balances"} {
		if x, ok := tools[n]; !ok || !x.Write || x.Module != tenancy.ModLedger {
			t.Fatalf("tool %s missing or not a ledger write tool", n)
		}
	}
	call := func(ctx context.Context, name string, args, out any) error {
		t.Helper()
		raw, _ := json.Marshal(args)
		res, err := tools[name].Call(ctx, d, raw)
		if err != nil {
			return err
		}
		if out != nil {
			b, _ := json.Marshal(res)
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatalf("%s: decode %s: %v", name, b, err)
			}
		}
		return nil
	}
	must := func(name string, args, out any) {
		t.Helper()
		if err := call(ctx, name, args, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	type account struct {
		ID, Code, Name, Category string
		NameEn                   string  `json:"name_en"`
		ParentID                 *string `json:"parent_id"`
		BankName                 string  `json:"bank_name"`
		BankAccountNumber        string  `json:"bank_account_number"`
		IsArchived               bool    `json:"is_archived"`
	}

	// create_account under a header found by code.
	var bank account
	must("create_account", map[string]any{"code": "1-1003", "name": "Bank Mandiri", "name_en": "Mandiri Bank", "category": "cash_bank",
		"parent_code": "1-1000", "bank_name": "Mandiri", "bank_account_number": "1230004567"}, &bank)
	header := testutil.Account(t, pool, biz.ID, "1-1000")
	if bank.ParentID == nil || *bank.ParentID != header.String() || bank.BankName != "Mandiri" || bank.Category != "cash_bank" {
		t.Fatalf("created: %+v", bank)
	}
	var he *httpjson.Error
	if err := call(ctx, "create_account", map[string]any{"code": "1-1003", "name": "Dobel", "category": "cash_bank"}, nil); !errors.As(err, &he) || he.Code != "code_taken" {
		t.Fatalf("want code_taken, got %v", err)
	}
	if err := call(ctx, "create_account", map[string]any{"code": "9-9999", "name": "X", "category": "nope"}, nil); !errors.As(err, &he) || he.Fields["category"] != "invalid_category" {
		t.Fatalf("want invalid_category, got %v", err)
	}

	// update_account patches only the given fields.
	var upd account
	must("update_account", map[string]any{"code": "1-1003", "name": "Bank Mandiri Operasional"}, &upd)
	if upd.ID != bank.ID || upd.Name != "Bank Mandiri Operasional" || upd.NameEn != "Mandiri Bank" || upd.BankName != "Mandiri" ||
		upd.BankAccountNumber != "1230004567" || upd.ParentID == nil || *upd.ParentID != header.String() || upd.Code != "1-1003" {
		t.Fatalf("patched: %+v", upd)
	}

	// Archive, then an archived account is refused in opening balances; restore it.
	must("update_account", map[string]any{"id": bank.ID, "is_archived": true}, &upd)
	if !upd.IsArchived || upd.Name != "Bank Mandiri Operasional" {
		t.Fatalf("archived: %+v", upd)
	}
	err := call(ctx, "set_opening_balances", map[string]any{"date": "2026-11-30", "lines": []map[string]any{
		{"account_code": "1-1003", "debit": "100"}}}, nil)
	if !errors.As(err, &he) || he.Fields["lines.0.account_id"] != "header_or_archived" {
		t.Fatalf("want header_or_archived, got %v", err)
	}
	must("update_account", map[string]any{"id": bank.ID, "is_archived": false, "new_code": "1-1004"}, &upd)
	if upd.IsArchived || upd.Code != "1-1004" {
		t.Fatalf("restored: %+v", upd)
	}

	// Opening balances: the difference goes to Opening Balance Equity; the
	// customer's receivable becomes an open opening invoice, not a line.
	var custID string
	if err := pool.QueryRow(ctx, `INSERT INTO contacts (business_id, code, name, is_customer) VALUES ($1, 'C-0001', 'Pelanggan', true) RETURNING id`, biz.ID).Scan(&custID); err != nil {
		t.Fatal(err)
	}
	var ob struct {
		EntryID string `json:"entry_id"`
		Date    string
		Lines   []struct {
			AccountCode string `json:"account_code"`
		}
		Documents []struct {
			Kind, Amount string
		}
	}
	must("set_opening_balances", map[string]any{"date": "2026-11-30", "lines": []map[string]any{
		{"account_code": "1-1001", "debit": "10000000"},
		{"account_id": bank.ID, "debit": "4000000"},
		{"account_code": "1-1200", "debit": "2000000", "contact_id": custID},
		{"account_code": "2-1000", "credit": "1500000"},
	}}, &ob)
	if ob.EntryID == "" || ob.Date != "2026-11-30" || len(ob.Lines) != 4 {
		t.Fatalf("opening: %+v", ob)
	}
	if len(ob.Documents) != 1 || ob.Documents[0].Kind != "invoice" || ob.Documents[0].Amount != "2000000" {
		t.Fatalf("opening documents: %+v", ob.Documents)
	}
	cash := testutil.Account(t, pool, biz.ID, "1-1001")
	ar := testutil.Account(t, pool, biz.ID, "1-1200")
	ap := testutil.Account(t, pool, biz.ID, "2-1000")
	obe := testutil.Account(t, pool, biz.ID, "3-9000")
	for _, c := range []struct {
		name, got, want string
	}{
		{"cash", testutil.Balance(t, pool, biz.ID, cash), "10000000.00"},
		{"bank", testutil.Balance(t, pool, biz.ID, mustParse(t, bank.ID)), "4000000.00"},
		{"ar", testutil.Balance(t, pool, biz.ID, ar), "2000000.00"},
		{"ap", testutil.Balance(t, pool, biz.ID, ap), "-1500000.00"},
		{"obe", testutil.Balance(t, pool, biz.ID, obe), "-14500000.00"},
	} {
		if c.got != c.want {
			t.Fatalf("%s balance %s, want %s", c.name, c.got, c.want)
		}
	}
	var arContact string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(debit - credit), 0)::numeric(20,2)::text FROM journal_lines WHERE business_id = $1 AND contact_id = $2`, biz.ID, custID).Scan(&arContact); err != nil {
		t.Fatal(err)
	}
	if arContact != "2000000.00" {
		t.Fatalf("contact AR %s", arContact)
	}
	balanced := func(want string) {
		t.Helper()
		var tb struct {
			TotalDebit  string `json:"total_debit"`
			TotalCredit string `json:"total_credit"`
		}
		must("trial_balance", map[string]any{"as_of": "2026-12-31"}, &tb)
		if tb.TotalDebit != tb.TotalCredit || tb.TotalDebit != want {
			t.Fatalf("trial balance %+v, want both %s", tb, want)
		}
	}
	balanced("16000000")

	// A second call replaces the whole set.
	must("set_opening_balances", map[string]any{"date": "2026-11-30", "lines": []map[string]any{
		{"account_code": "1-1001", "debit": "5000000"},
		{"account_code": "3-1000", "credit": "5000000"},
	}}, &ob)
	for _, c := range []struct {
		name, got, want string
	}{
		{"cash", testutil.Balance(t, pool, biz.ID, cash), "5000000.00"},
		{"bank", testutil.Balance(t, pool, biz.ID, mustParse(t, bank.ID)), "0.00"},
		{"ar", testutil.Balance(t, pool, biz.ID, ar), "0.00"},
		{"obe", testutil.Balance(t, pool, biz.ID, obe), "0.00"},
	} {
		if c.got != c.want {
			t.Fatalf("after replace: %s balance %s, want %s", c.name, c.got, c.want)
		}
	}
	balanced("5000000")
	var live int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE business_id = $1 AND source_type = 'opening_balance' AND reversed_by IS NULL AND reversal_of IS NULL`, biz.ID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Fatalf("live opening entries %d", live)
	}

	// Locked period.
	if _, err := pool.Exec(ctx, `UPDATE businesses SET lock_date = '2026-11-30' WHERE id = $1`, biz.ID); err != nil {
		t.Fatal(err)
	}
	locked, err := tenancy.Load(ctx, pool, biz.ID, biz.UserID)
	if err != nil {
		t.Fatal(err)
	}
	err = call(tenancy.With(ctx, locked), "set_opening_balances", map[string]any{"date": "2026-11-30", "lines": []map[string]any{
		{"account_code": "1-1001", "debit": "1"}}}, nil)
	if !errors.As(err, &he) || he.Code != "period_locked" {
		t.Fatalf("want period_locked, got %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE business_id = $1 AND entity IN ('account', 'opening_balance')`, biz.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 6 { // create, 3 updates, 2 opening balances
		t.Fatalf("audit rows %d", n)
	}

	// Batch: a header and its child in reverse order; all or nothing.
	var batch struct {
		Created  int
		Accounts []struct{ ID, Code string }
	}
	must("create_accounts", map[string]any{"accounts": []map[string]any{
		{"code": "6-5001", "name": "AWS", "category": "expense", "parent_code": "6-5000"},
		{"code": "6-5000", "name": "Biaya Cloud", "category": "expense", "is_header": true},
	}}, &batch)
	if batch.Created != 2 || batch.Accounts[0].Code != "6-5001" || batch.Accounts[1].Code != "6-5000" {
		t.Fatalf("batch %+v", batch)
	}
	err = call(ctx, "create_accounts", map[string]any{"accounts": []map[string]any{
		{"code": "6-5002", "name": "OpenAI", "category": "expense", "parent_code": "6-5000"},
		{"code": "6-5003", "name": "", "category": "expense"},
	}}, nil)
	if !errors.As(err, &he) || len(he.Fields) == 0 {
		t.Fatalf("want field error, got %v", err)
	}
	for k := range he.Fields {
		if !strings.HasPrefix(k, "accounts.1.") {
			t.Fatalf("field %s", k)
		}
	}
	var batchN int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE business_id = $1 AND code = '6-5002'`, biz.ID).Scan(&batchN)
	if batchN != 0 {
		t.Fatal("batch was not all or nothing")
	}
}

func mustParse(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
