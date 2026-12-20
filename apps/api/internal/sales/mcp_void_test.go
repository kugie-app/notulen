package sales_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func TestMCPVoidAndDepositTools(t *testing.T) {
	f := setup(t)
	ctx := f.bizCtx()
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	for name, action := range map[string]tenancy.Action{"void_invoice": tenancy.Delete, "void_payment": tenancy.Delete,
		"create_customer_deposit": tenancy.Create, "apply_customer_deposit": tenancy.Create, "void_customer_deposit": tenancy.Delete} {
		tl, ok := tools[name]
		if !ok {
			t.Fatalf("tool %s missing", name)
		}
		if !tl.Write || tl.Module != tenancy.ModSales || tl.Action != action {
			t.Fatalf("tool %s: write %v module %v action %v", name, tl.Write, tl.Module, tl.Action)
		}
	}
	try := func(name string, args any) (any, error) {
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
	fails := func(code, name string, args any) {
		t.Helper()
		_, err := try(name, args)
		var he *httpjson.Error
		if !errors.As(err, &he) || he.Code != code {
			t.Fatalf("%s: want %s, got %v", name, code, err)
		}
	}
	newInvoice := func() *sales.Invoice {
		t.Helper()
		return call("create_invoice", map[string]any{"customer_id": f.customer, "date": "2026-12-01", "due_date": "2027-01-31",
			"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": "1000000", "tax_codes": []string{"PPN12"}}}}).(*sales.Invoice)
	}

	// Void an unpaid invoice by number: the ledger is back to zero.
	inv := newInvoice()
	eq(t, "AR after invoice", f.balance("1-1200"), "1110000")
	got := call("void_invoice", map[string]any{"number": inv.Number}).(*sales.Invoice)
	if got.State != "void" {
		t.Fatalf("void_invoice state %s", got.State)
	}
	eq(t, "AR after void", f.balance("1-1200"), "0")
	f.trialBalanceZero()
	fails("document_void", "void_invoice", map[string]any{"id": inv.ID.String()})

	// A paid invoice can't be voided (same rule as the HTTP path); void the
	// payment first, then the invoice.
	inv = newInvoice()
	p := call("record_payment", map[string]any{"invoice_number": inv.Number, "date": "2026-12-05"}).(*sales.Payment)
	fails("has_payments", "void_invoice", map[string]any{"number": inv.Number})
	vp := call("void_payment", map[string]any{"number": p.Number}).(*sales.Payment)
	if vp.State != "void" {
		t.Fatalf("void_payment state %s", vp.State)
	}
	got = call("get_invoice", map[string]any{"id": inv.ID.String()}).(*sales.Invoice)
	eq(t, "balance after payment void", got.Balance, "1110000")
	eq(t, "bank after payment void", f.balance("1-1101"), "0")
	call("void_invoice", map[string]any{"id": inv.ID.String()})
	eq(t, "AR", f.balance("1-1200"), "0")
	f.trialBalanceZero()

	// Customer deposit: create, apply to an invoice, the invoice balance drops.
	dep := call("create_customer_deposit", map[string]any{"contact_id": f.customer, "date": "2026-12-02", "amount": "500000",
		"account_code": "1-1101", "notes": "DP proyek"}).(*sales.Deposit)
	eq(t, "deposit liability", f.balance("2-1200"), "-500000")
	eq(t, "bank", f.balance("1-1101"), "500000")
	inv = newInvoice()
	dep = call("apply_customer_deposit", map[string]any{"deposit_number": dep.Number, "invoice_number": inv.Number, "date": "2026-12-03"}).(*sales.Deposit)
	eq(t, "deposit applied", dep.Applied, "500000")
	eq(t, "deposit balance", dep.Balance, "0")
	got = call("get_invoice", map[string]any{"id": inv.ID.String()}).(*sales.Invoice)
	eq(t, "invoice balance after deposit", got.Balance, "610000")
	eq(t, "deposit liability after apply", f.balance("2-1200"), "0")
	eq(t, "AR after apply", f.balance("1-1200"), "610000")
	fails("deposit_applied", "void_customer_deposit", map[string]any{"id": dep.ID.String()})
	fails("invalid", "apply_customer_deposit", map[string]any{"deposit_id": dep.ID.String(), "invoice_number": "INV/NOPE"})

	// An unapplied deposit voids cleanly.
	dep2 := call("create_customer_deposit", map[string]any{"contact_id": f.customer, "date": "2026-12-04", "amount": "250000"}).(*sales.Deposit)
	eq(t, "deposit liability", f.balance("2-1200"), "-250000")
	dep2 = call("void_customer_deposit", map[string]any{"number": dep2.Number}).(*sales.Deposit)
	if dep2.State != "void" {
		t.Fatalf("deposit state %s", dep2.State)
	}
	eq(t, "deposit liability after void", f.balance("2-1200"), "0")
	f.trialBalanceZero()

	// Locked period: every write tool refuses.
	f.c.Do("PUT", f.c.B("/lock-date"), map[string]any{"lock_date": "2026-12-15"}, nil)
	ctx = f.bizCtx()
	fails("period_locked", "void_invoice", map[string]any{"id": inv.ID.String()})
	fails("period_locked", "create_customer_deposit", map[string]any{"contact_id": f.customer, "date": "2026-12-10", "amount": "1000"})
	fails("period_locked", "apply_customer_deposit", map[string]any{"deposit_id": dep.ID.String(), "invoice_id": inv.ID.String(), "date": "2026-12-10"})
}
