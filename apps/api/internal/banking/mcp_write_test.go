package banking

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
)

func (f *fx) mcp(name string, args any) (any, error) {
	f.t.Helper()
	raw, _ := json.Marshal(args)
	for _, x := range app.MCPTools() {
		if x.Name == name {
			return x.Call(f.ctx, &app.Deps{Pool: f.pool}, raw)
		}
	}
	f.t.Fatalf("no tool %s", name)
	return nil, nil
}

func (f *fx) mustMCP(name string, args any) any {
	f.t.Helper()
	out, err := f.mcp(name, args)
	f.must(err)
	return out
}

func TestMCPImportStatement(t *testing.T) {
	f := setup(t)
	data, err := os.ReadFile("statement/testdata/generic_id.csv")
	f.must(err)
	file := map[string]any{"name": "generic_id.csv", "content_base64": base64.StdEncoding.EncodeToString(data), "content_type": "text/csv"}

	formats := f.mustMCP("list_statement_formats", nil).(map[string]any)
	if names := formats["formats"].([]string); names[0] != "auto" || names[len(names)-1] != "custom" {
		t.Fatalf("formats %v", names)
	}

	// Dry run saves nothing.
	prev := f.mustMCP("import_statement", map[string]any{"bank_account_id": "1-1101", "file": file, "dry_run": true}).(ImportPreview)
	b, _ := json.Marshal(prev)
	if len(f.lines("")) != 0 || !strings.Contains(string(b), "Setoran tunai") {
		t.Fatalf("dry run %s", b)
	}

	res := f.mustMCP("import_statement", map[string]any{"bank_account_id": f.acct("1-1101").String(), "file": file}).(ImportResult)
	if res.RowsImported != 2 || res.RowsDuplicate != 0 {
		t.Fatalf("import %+v", res)
	}
	// URL-safe, unpadded base64 is accepted; the same lines are duplicates.
	file["content_base64"] = base64.RawURLEncoding.EncodeToString(data)
	res = f.mustMCP("import_statement", map[string]any{"bank_account_id": "1-1101", "format": "auto", "file": file}).(ImportResult)
	if res.RowsImported != 0 || res.RowsDuplicate != 2 {
		t.Fatalf("re-import %+v", res)
	}
	if n := len(f.lines("unmatched")); n != 2 {
		t.Fatalf("lines %d", n)
	}
	var audited int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE business_id = $1 AND entity = 'bank_statement' AND action = 'import'`, f.b.ID).Scan(&audited))
	if audited != 2 {
		t.Fatalf("audit %d", audited)
	}

	_, err = f.mcp("import_statement", map[string]any{"bank_account_id": "1-1101", "file": map[string]any{"name": "x.csv", "content_base64": "!!not base64!!"}})
	if !isCode(err, "invalid") || !strings.Contains(errFields(err), "invalid_base64") {
		t.Fatalf("bad base64: %v", err)
	}
	big := base64.StdEncoding.EncodeToString(make([]byte, MaxMCPStatementBytes+1))
	_, err = f.mcp("import_statement", map[string]any{"bank_account_id": "1-1101", "file": map[string]any{"name": "big.csv", "content_base64": big}})
	if !isCode(err, "invalid") || !strings.Contains(errFields(err), "too_large") {
		t.Fatalf("too large: %v", err)
	}
	_, err = f.mcp("import_statement", map[string]any{"bank_account_id": "9-9999", "file": file})
	if !isCode(err, "invalid") {
		t.Fatalf("unknown account: %v", err)
	}
}

func errFields(err error) string {
	b, _ := json.Marshal(err)
	return string(b) + err.Error()
}

func TestMCPTransferAndTransaction(t *testing.T) {
	f := setup(t)
	tr := f.mustMCP("create_bank_transfer", map[string]any{"date": "2026-12-03", "from_account_id": "1-1101", "to_account_id": f.acct("1-1001").String(),
		"amount": "1000000", "fee": "6500", "memo": "Tarik kas"}).(sqlc.BankTransfer)
	if tr.Number != "TRF/2026/12/0001" {
		t.Fatalf("number %s", tr.Number)
	}
	if f.bal("1-1101") != "-1006500.00" || f.bal("1-1001") != "1000000.00" || f.bal("8-1000") != "6500.00" {
		t.Fatalf("balances bank %s cash %s fee %s", f.bal("1-1101"), f.bal("1-1001"), f.bal("8-1000"))
	}
	voided := f.mustMCP("void_bank_transfer", map[string]any{"id": tr.ID.String()}).(sqlc.BankTransfer)
	if voided.VoidedAt == nil || f.bal("1-1101") != "0.00" || f.bal("1-1001") != "0.00" || f.bal("8-1000") != "0.00" {
		t.Fatalf("void transfer: bank %s", f.bal("1-1101"))
	}
	if _, err := f.mcp("create_bank_transfer", map[string]any{"date": "2026-12-03", "from_account_id": "1-1101", "to_account_id": "1-1101", "amount": "1"}); !isCode(err, "invalid") {
		t.Fatalf("same account: %v", err)
	}
	if _, err := f.mcp("create_bank_transfer", map[string]any{"date": "2026-12-03", "from_account_id": "1-1101", "to_account_id": "1-1001", "amount": "abc"}); !isCode(err, "invalid") {
		t.Fatalf("bad amount: %v", err)
	}

	rcv := f.mustMCP("create_bank_transaction", map[string]any{"kind": "receive", "date": "2026-12-04", "account_id": "1-1101",
		"lines": []map[string]any{{"account_id": "3-1000", "amount": "5000000", "description": "Setoran modal"}}}).(TxView)
	spend := f.mustMCP("create_bank_transaction", map[string]any{"kind": "spend", "date": "2026-12-05", "account_id": f.acct("1-1101").String(),
		"lines": []map[string]any{{"account_id": f.acct("6-1005").String(), "amount": "250000"}}}).(TxView)
	if rcv.Number != "BKM/2026/12/0001" || spend.Number != "BKK/2026/12/0001" {
		t.Fatalf("numbers %s %s", rcv.Number, spend.Number)
	}
	if f.bal("1-1101") != "4750000.00" || f.bal("3-1000") != "-5000000.00" || f.bal("6-1005") != "250000.00" {
		t.Fatalf("bank %s", f.bal("1-1101"))
	}
	v := f.mustMCP("void_bank_transaction", map[string]any{"id": spend.ID.String()}).(TxView)
	if v.VoidedAt == nil || f.bal("6-1005") != "0.00" || f.bal("1-1101") != "5000000.00" {
		t.Fatalf("void spend: expense %s", f.bal("6-1005"))
	}
	if _, err := f.mcp("create_bank_transaction", map[string]any{"kind": "gift", "date": "2026-12-05", "account_id": "1-1101",
		"lines": []map[string]any{{"account_id": "6-1005", "amount": "1"}}}); !isCode(err, "invalid") {
		t.Fatalf("bad kind: %v", err)
	}
	var audited int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE business_id = $1 AND action = 'void' AND entity IN ('bank_transfer', 'bank_spend')`, f.b.ID).Scan(&audited))
	if audited != 2 {
		t.Fatalf("void audits %d", audited)
	}
	f.assertBalancedBooks()
}
