package sales_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
)

// A customer's receivable entered with the opening balances becomes an
// open invoice per line: ageing shows it, a payment settles it, and
// re-entering the set replaces it (refused once one is paid).
func TestOpeningReceivablesBecomeInvoices(t *testing.T) {
	f := setup(t)
	ctx := f.bizCtx()
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	try := func(name string, args any) (any, error) {
		t.Helper()
		raw, _ := json.Marshal(args)
		return tools[name].Call(ctx, f.c.Deps, raw)
	}
	call := func(name string, args any) any {
		t.Helper()
		out, err := try(name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	opening := func(lines ...map[string]any) (any, error) {
		return try("set_opening_balances", map[string]any{"date": "2026-12-18", "lines": lines})
	}
	ar := func(number, date, due, amount string) map[string]any {
		return map[string]any{"account_code": "1-1200", "debit": amount, "contact_id": f.customer, "number": number, "date": date, "due_date": due}
	}
	bank := map[string]any{"account_code": "1-1101", "debit": "5000000"}
	if _, err := opening(bank, ar("INV-000018", "2026-11-01", "2026-11-15", "1912350"), ar("INV-000020", "2026-12-01", "2026-12-15", "1931512")); err != nil {
		t.Fatal(err)
	}
	ageing := func() string {
		t.Helper()
		out := call("ar_ageing", map[string]any{"as_of": "2026-12-31"}).(map[string]any)
		b, _ := json.Marshal(out["total"])
		var tot struct{ Total string }
		_ = json.Unmarshal(b, &tot)
		return tot.Total
	}
	if got := ageing(); got != "3843862" {
		t.Fatalf("ageing total %s", got)
	}
	eq(t, "1-1200", f.balance("1-1200"), "3843862")
	eq(t, "3-9000", f.balance("3-9000"), "-8843862")
	inv := call("get_invoice", map[string]any{"number": "INV-000018"}).(*sales.Invoice)
	if inv.DueDate.Format("2006-01-02") != "2026-11-15" || inv.Date.Format("2006-01-02") != "2026-11-01" {
		t.Fatalf("opening invoice dates %v %v", inv.Date, inv.DueDate)
	}

	// Re-entering the same set replaces the invoices and keeps the numbers.
	if _, err := opening(bank, ar("INV-000018", "2026-11-01", "2026-11-15", "1912350"), ar("INV-000020", "2026-12-01", "2026-12-15", "1931512")); err != nil {
		t.Fatal(err)
	}
	eq(t, "1-1200", f.balance("1-1200"), "3843862")
	f.trialBalanceZero()

	// Paid: the unchanged set is accepted as it is; dropping the paid
	// invoice is refused.
	p := call("record_payment", map[string]any{"invoice_number": "INV-000018", "date": "2026-12-20"}).(*sales.Payment)
	if _, err := opening(bank, ar("INV-000018", "2026-11-01", "2026-11-15", "1912350"), ar("INV-000020", "2026-12-01", "2026-12-15", "1931512")); err != nil {
		t.Fatalf("unchanged set after payment: %v", err)
	}
	if got := ageing(); got != "1931512" {
		t.Fatalf("ageing after payment %s", got)
	}
	var he *httpjson.Error
	if _, err := opening(bank, ar("INV-000020", "2026-12-01", "2026-12-15", "1931512")); !errors.As(err, &he) || he.Code != "opening_document_paid" {
		t.Fatalf("want opening_document_paid, got %v", err)
	}
	call("void_payment", map[string]any{"id": p.ID.String()})
	res := call("set_opening_balances", map[string]any{"date": "2026-12-18", "lines": []map[string]any{bank, ar("INV-000020", "2026-12-01", "2026-12-15", "1931512")}}).(map[string]any)
	b, _ := json.Marshal(res["documents"])
	var docs []struct{ Number, Kind string }
	_ = json.Unmarshal(b, &docs)
	if len(docs) != 1 || docs[0].Number != "INV-000020" || docs[0].Kind != "invoice" {
		t.Fatalf("documents %s", b)
	}
	eq(t, "1-1200", f.balance("1-1200"), "1931512")
	f.trialBalanceZero()
}
