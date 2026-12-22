package purchases_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

// A supplier's payable entered with the opening balances becomes an open
// bill per line, keeping the supplier's number, and AP ageing shows it.
func TestOpeningPayablesBecomeBills(t *testing.T) {
	e := setup(t)
	tools := map[string]app.MCPTool{}
	for _, tl := range app.MCPTools() {
		tools[tl.Name] = tl
	}
	d := &app.Deps{Pool: e.pool, Log: testutil.Logger()}
	call := func(name string, args any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := tools[name].Call(e.ctx, d, raw)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, _ := json.Marshal(out)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	ap := func(number, amount string) map[string]any {
		return map[string]any{"account_code": "2-1000", "credit": amount, "contact_id": e.sup.String(), "number": number, "date": "2026-12-01", "due_date": "2027-01-10"}
	}
	res := call("set_opening_balances", map[string]any{"date": "2026-12-18", "lines": []map[string]any{
		{"account_code": "1-1101", "debit": "1000000"}, ap("AWS-77", "300000"), ap("AWS-78", "200000")}})
	if docs := res["documents"].([]any); len(docs) != 2 {
		t.Fatalf("documents %v", res["documents"])
	}
	var open, n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(balance), 0)::int FROM purchase_bills WHERE business_id = $1 AND is_opening AND status = 'open'`, e.b.ID).Scan(&n, &open)
	if n != 2 || open != 500000 {
		t.Fatalf("opening bills %d, balance %d", n, open)
	}
	age := call("ap_ageing", map[string]any{"as_of": "2026-12-31"})
	if age["total"] != "500000" {
		t.Fatalf("ap ageing %v", age["total"])
	}
	ids := func() string {
		var v string
		_ = e.pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(id::text, ',' ORDER BY id), '') FROM purchase_bills WHERE business_id = $1 AND is_opening AND status = 'open'`, e.b.ID).Scan(&v)
		return v
	}
	before := ids()
	// Re-entered unchanged: the same bills stay.
	call("set_opening_balances", map[string]any{"date": "2026-12-18", "lines": []map[string]any{
		{"account_code": "1-1101", "debit": "1000000"}, ap("AWS-77", "300000"), ap("AWS-78", "200000")}})
	if ids() != before {
		t.Fatal("unchanged bills were replaced")
	}
	// Re-entered without them: the set has none.
	call("set_opening_balances", map[string]any{"date": "2026-12-18", "lines": []map[string]any{{"account_code": "1-1101", "debit": "1000000"}}})
	if ids() != "" {
		t.Fatal("bills left")
	}
}
