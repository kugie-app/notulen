package sales_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func (f *fx) bizCtx() context.Context {
	f.t.Helper()
	var owner uuid.UUID
	if err := f.c.Deps.Pool.QueryRow(context.Background(), `SELECT user_id FROM memberships WHERE business_id = $1 LIMIT 1`, f.c.BusinessID).Scan(&owner); err != nil {
		f.t.Fatal(err)
	}
	b, err := tenancy.Load(context.Background(), f.c.Deps.Pool, f.c.BusinessID, owner)
	if err != nil {
		f.t.Fatal(err)
	}
	return tenancy.With(context.Background(), b)
}

func TestAutomaticRemindersSkipWhenCapped(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	inv := f.invoice(map[string]any{"date": "2026-12-01", "due_date": "2026-12-10", "lines": []any{f.line("", "1", "1000")}})
	if _, err := f.c.Deps.Pool.Exec(ctx, `UPDATE businesses SET invoice_settings = invoice_settings || '{"reminders": [1, 7]}' WHERE id = $1`, f.c.BusinessID); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 3, 0, 0, 0, time.UTC) // 10:00 WIB, one day after due
	n, err := sales.RunRemindersFor(ctx, f.c.Deps, f.c.BusinessID, now)
	if err != nil || n != 1 {
		t.Fatalf("reminders %d %v", n, err)
	}
	// Idempotent per offset.
	if n, _ := sales.RunRemindersFor(ctx, f.c.Deps, f.c.BusinessID, now); n != 0 {
		t.Fatalf("second run sent %d", n)
	}
	// Fill the daily cap, then the 7-day reminder is skipped (no error).
	for {
		st, _ := f.c.Raw("POST", f.c.B("/sales/invoices/"+inv.ID+"/send"), map[string]any{})
		if st == 402 {
			break
		}
		if st != 200 {
			t.Fatalf("send %d", st)
		}
	}
	later := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	// The cap counts today's customer emails (real clock), already full.
	n, err = sales.RunRemindersFor(ctx, f.c.Deps, f.c.BusinessID, later)
	if err != nil || n != 0 {
		t.Fatalf("capped run: %d %v", n, err)
	}
	var rows int
	_ = f.c.Deps.Pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoice_reminders WHERE invoice_id = $1`, inv.ID).Scan(&rows)
	if rows != 1 {
		t.Fatalf("reminder rows %d (capped send must roll back)", rows)
	}
}

func TestSettleClaimFromBankMatch(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000000")}})
	ctx := f.bizCtx()
	var claimID uuid.UUID
	if err := f.c.Deps.Pool.QueryRow(ctx, `INSERT INTO payment_claims (business_id, invoice_id, payer_name, amount, paid_date) VALUES ($1, $2, 'Budi', 1110000, '2026-12-05') RETURNING id`,
		f.c.BusinessID, inv.ID).Scan(&claimID); err != nil {
		t.Fatal(err)
	}
	// The bank line says 1.200.000: the excess becomes customer credit.
	var pid uuid.UUID
	err := dbx.WithTx(ctx, f.c.Deps.Pool, func(tx pgx.Tx) (err error) {
		pid, err = sales.SettleClaim(ctx, f.c.Deps, tx, claimID, uuid.Nil, time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), money.MustParse("1200000"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sales.GetPayment(ctx, f.c.Deps.Pool, pid)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "overpayment", p.Overpayment, "90000")
	eq(t, "AR", f.balance("1-1200"), "0")
	f.trialBalanceZero()
}

func TestMCPTools(t *testing.T) {
	f := setup(t)
	ctx := f.bizCtx()
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	call := func(name string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := tools[name].Call(ctx, f.c.Deps, raw)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	for _, n := range []string{"list_invoices", "get_invoice", "ar_ageing", "create_invoice", "record_payment"} {
		if _, ok := tools[n]; !ok {
			t.Fatalf("tool %s missing", n)
		}
	}
	inv := call("create_invoice", map[string]any{"customer_id": f.customer, "date": "2026-12-01", "due_date": "2027-01-31",
		"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": "1000000", "tax_codes": []string{"PPN12"}}}}).(*sales.Invoice)
	eq(t, "mcp total", inv.Total, "1110000")
	p := call("record_payment", map[string]any{"invoice_number": inv.Number, "date": "2026-12-05",
		"withholdings": []map[string]any{{"kind": "PPH23", "rate": "2"}}}).(*sales.Payment)
	eq(t, "mcp cash", *p.Amount, "1090000")
	got := call("get_invoice", map[string]any{"number": inv.Number}).(*sales.Invoice)
	if got.Status != "paid" {
		t.Fatalf("status %s", got.Status)
	}
	call("list_invoices", map[string]any{"status": "paid"})
	call("ar_ageing", map[string]any{"as_of": "2026-12-31"})
}
