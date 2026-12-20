package purchases_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

func TestPurchaseMCPVoidTools(t *testing.T) {
	e := setup(t)
	tools := map[string]app.MCPTool{}
	for _, tl := range app.MCPTools() {
		tools[tl.Name] = tl
	}
	for _, n := range []string{"void_bill", "void_bill_payment"} {
		tl, ok := tools[n]
		if !ok {
			t.Fatalf("tool %s not registered", n)
		}
		if !tl.Write || tl.Module != tenancy.ModPurchases || tl.Action != tenancy.Delete {
			t.Fatalf("tool %s flags: %+v", n, tl)
		}
	}
	d := &app.Deps{Pool: e.pool, Log: testutil.Logger()}
	try := func(name string, args any) (map[string]any, error) {
		raw, _ := json.Marshal(args)
		out, err := tools[name].Call(e.ctx, d, raw)
		if err != nil {
			return nil, err
		}
		b, _ := json.Marshal(out)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m, nil
	}
	call := func(name string, args any) map[string]any {
		t.Helper()
		m, err := try(name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return m
	}
	fails := func(code, name string, args any) {
		t.Helper()
		_, err := try(name, args)
		var he *httpjson.Error
		if !errors.As(err, &he) || he.Code != code {
			t.Fatalf("%s: want %s, got %v", name, code, err)
		}
	}
	newBill := func(date string) map[string]any {
		t.Helper()
		return call("create_bill", map[string]any{"supplier_id": e.sup.String(), "date": date,
			"lines": []map[string]any{{"account_code": "6-1003", "description": "Langganan software", "unit_price": "1000000", "tax_codes": []string{"PPN12", "PPH23-SOFTWARE"}}}})
	}

	bill := newBill("2026-12-01")
	e.eq("ap", e.bal("2-1000"), "-1090000")
	p := call("record_bill_payment", map[string]any{"bill_number": bill["number"], "date": "2026-12-10", "account_code": "1-1101"})

	// A paid bill can't be voided; void the payment (by number) first.
	fails("bill_has_payments", "void_bill", map[string]any{"number": bill["number"]})
	vp := call("void_bill_payment", map[string]any{"number": p["number"]})
	if vp["status"] != "void" {
		t.Fatalf("payment status %v", vp["status"])
	}
	e.eq("ap after payment void", e.bal("2-1000"), "-1090000")
	e.eq("bank after payment void", e.bal("1-1101"), "0")
	fails("document_void", "void_bill_payment", map[string]any{"id": p["id"]})

	vb := call("void_bill", map[string]any{"id": bill["id"]})
	if vb["status"] != "void" {
		t.Fatalf("bill status %v", vb["status"])
	}
	for _, code := range []string{"2-1000", "1-1101", "6-1003"} {
		e.eq(code+" after void", e.bal(code), "0")
	}
	e.trialBalanceZero()
	fails("not_found", "void_bill", map[string]any{"number": "BILL/NOPE"})

	// Locked period refuses both voids.
	bill = newBill("2026-11-20")
	p = call("record_bill_payment", map[string]any{"bill_id": bill["id"], "date": "2026-11-25", "account_code": "1-1101", "amount": "100000"})
	lock := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	e.b.LockDate = &lock
	e.ctx = tenancy.With(e.ctx, e.b)
	fails("period_locked", "void_bill_payment", map[string]any{"id": p["id"]})
	fails("period_locked", "void_bill", map[string]any{"id": bill["id"]})
}
