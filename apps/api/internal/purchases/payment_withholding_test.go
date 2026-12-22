package purchases_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

// serviceBill is Rp5.000.000 + PPN 550.000, with no PPh on the bill.
func (e *env) serviceBill(taxes ...string) *purchases.Bill {
	e.t.Helper()
	ids := []uuid.UUID{e.tax("PPN12")}
	for _, c := range taxes {
		ids = append(ids, e.tax(c))
	}
	bill := &purchases.Bill{SupplierID: e.sup, Date: day("2026-11-20"), SupplierInvoiceNumber: "INV-SUP-1", Lines: []purchases.BillLine{
		{AccountID: e.acctp("6-1002"), Qty: d("1"), UnitPrice: d("5000000"), TaxIDs: ids}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, bill) })
	return bill
}

func (e *env) payment(bill *purchases.Bill, amount, base string) *purchases.Payment {
	w := purchases.Withholding{TaxID: e.tax("PPH23-TEKNIK")}
	if base != "" {
		w.Base = d(base)
	}
	return &purchases.Payment{Date: day("2026-12-10"), SupplierID: e.sup, AccountID: e.acct("1-1101"), Amount: d(amount),
		Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d(amount), Withholdings: []purchases.Withholding{w}}}}
}

func (e *env) pay(p *purchases.Payment) {
	e.t.Helper()
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, p) })
}

func (e *env) bill(id uuid.UUID) purchases.Bill {
	e.t.Helper()
	b, err := purchases.GetBill(e.ctx, e.pool, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *env) withheld(period string) []vat.Withholding {
	e.t.Helper()
	p, ok := vat.ParsePeriod(period)
	if !ok {
		e.t.Fatal(period)
	}
	ws, err := vat.Withheld(e.ctx, e.pool, vat.WithholdingFilter{From: p.Start, To: p.End()})
	if err != nil {
		e.t.Fatal(err)
	}
	return ws
}

func TestWithholdWhenPaying(t *testing.T) {
	e := setup(t)
	bill := e.serviceBill()
	e.eq("ap before", e.bal("2-1000"), "-5550000")
	p := e.payment(bill, "5450000", "")
	e.pay(p)

	// The bank pays the net; PPh 2% of the DPP is owed to the tax office.
	e.eq("bank", e.bal("1-1101"), "-5450000")
	e.eq("pph23 payable", e.bal("2-1303"), "-100000")
	e.eq("ap", e.bal("2-1000"), "0")
	e.trialBalanceZero()
	got := e.bill(bill.ID)
	if got.Status != "paid" || !got.Balance.IsZero() || len(got.Withholdings) != 0 {
		t.Fatalf("bill = %s balance %s withholdings %v", got.Status, got.Balance, got.Withholdings)
	}
	if s := got.Settlements[0]; !s.Amount.Equal(d("5550000")) || !s.Withheld.Equal(d("100000")) {
		t.Fatalf("settlement %+v", s)
	}
	if rows, err := purchases.APAgeing(e.ctx, e.pool, day("2026-12-31").Time, nil); err != nil || len(rows) != 0 {
		t.Fatalf("ageing %v %v", rows, err)
	}

	// The slip belongs to the payment's month and refers to the bill.
	if ws := e.withheld("2026-11"); len(ws) != 0 {
		t.Fatalf("November has %d withholdings", len(ws))
	}
	ws := e.withheld("2026-12")
	if len(ws) != 1 || ws[0].SourceType != "purchase_payment" || ws[0].SourceID != p.ID || !ws[0].Amount.Equal(d("100000")) ||
		!ws[0].Base.Equal(d("5000000")) || ws[0].DocumentDate.Format("2006-01-02") != "2026-11-20" || ws[0].Reference != "INV-SUP-1" ||
		ws[0].Path != "/purchases/payments/"+p.ID.String() {
		t.Fatalf("withheld %+v", ws)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE contacts SET tax_id_type='NPWP', tax_id_number='0012345678901000', nitku='0012345678901000000000' WHERE id=$1`, e.sup); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE businesses SET npwp='0098765432101000', nitku='0098765432101000000000' WHERE id=$1`, e.b.ID); err != nil {
		t.Fatal(err)
	}
	period, _ := vat.ParsePeriod("2026-12")
	xml, n, err := vat.BPPUXML(e.ctx, e.pool, period)
	if err != nil || n != 1 || !strings.Contains(string(xml), "2026-11-20") || !strings.Contains(string(xml), "2026-12-10") {
		t.Fatalf("bppu: %d %v\n%s", n, err, xml)
	}
}

func TestWithholdOverPartialPayments(t *testing.T) {
	e := setup(t)
	bill := e.serviceBill()
	e.pay(e.payment(bill, "2725000", "2500000"))
	if b := e.bill(bill.ID); b.Status != "partial" || !b.Balance.Equal(d("2775000")) {
		t.Fatalf("after first: %s %s", b.Status, b.Balance)
	}
	e.fails("invalid", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, e.payment(bill, "100000", "2500001")) })
	last := e.payment(bill, "2725000", "") // the rest of the DPP
	e.pay(last)
	if !last.Allocations[0].Withholdings[0].Base.Equal(d("2500000")) {
		t.Fatalf("base %s", last.Allocations[0].Withholdings[0].Base)
	}
	if b := e.bill(bill.ID); b.Status != "paid" {
		t.Fatalf("status %s balance %s", b.Status, b.Balance)
	}
	e.eq("pph23", e.bal("2-1303"), "-100000")
	e.trialBalanceZero()
}

func TestWithholdOnPaymentRefusals(t *testing.T) {
	e := setup(t)
	// Already withheld when the bill was recorded.
	onBill := e.serviceBill("PPH23-TEKNIK")
	e.fails("invalid", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, e.payment(onBill, "1000000", "")) })
	bill := e.serviceBill()
	// PPN is not withheld from the supplier.
	p := e.payment(bill, "1000000", "")
	p.Allocations[0].Withholdings[0].TaxID = e.tax("PPN12")
	e.fails("invalid", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, p) })
	// The same tax twice on one bill.
	p = e.payment(bill, "1000000", "1000000")
	p.Allocations[0].Withholdings = append(p.Allocations[0].Withholdings, p.Allocations[0].Withholdings[0])
	e.fails("invalid", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, p) })
	// Cash plus PPh above the balance.
	e.fails("bill_overpaid", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, e.payment(bill, "5550000", "")) })
	e.eq("nothing posted", e.bal("1-1101"), "0")
}

func TestEditAndVoidPaymentWithWithholding(t *testing.T) {
	e := setup(t)
	bill := e.serviceBill()
	p := e.payment(bill, "5450000", "")
	e.pay(p)
	id := p.Allocations[0].Withholdings[0].ID
	e.do(func(tx pgx.Tx) error { return purchases.SetWithholdingSlip(e.ctx, tx, id, "BP-001", day("2026-12-12")) })

	// Saving again keeps the slip and doesn't withhold twice.
	again := e.payment(bill, "5450000", "")
	again.ID, again.Memo = p.ID, "edited"
	e.pay(again)
	got, err := purchases.GetPayment(e.ctx, e.pool, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := got.Allocations[0].Withholdings; len(w) != 1 || w[0].SlipNumber != "BP-001" || w[0].SlipDate.Format("2006-01-02") != "2026-12-12" || !got.Withheld.Equal(d("100000")) {
		t.Fatalf("after edit: %+v withheld %s", w, got.Withheld)
	}
	e.eq("pph23 after edit", e.bal("2-1303"), "-100000")

	// Editing the bill keeps the payment's PPh, and can't add the same PPh.
	b := e.bill(bill.ID)
	b.Memo = "note"
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &b) })
	if ws := e.withheld("2026-12"); len(ws) != 1 {
		t.Fatalf("bill edit left %d withholdings", len(ws))
	}
	b = e.bill(bill.ID)
	b.Lines[0].TaxIDs = append(b.Lines[0].TaxIDs, e.tax("PPH23-TEKNIK"))
	e.fails("withheld_on_payment", func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &b) })

	e.do(func(tx pgx.Tx) error { return purchases.VoidPayment(e.ctx, tx, p.ID) })
	e.eq("pph23 after void", e.bal("2-1303"), "0")
	e.eq("ap after void", e.bal("2-1000"), "-5550000")
	if ws := e.withheld("2026-12"); len(ws) != 0 {
		t.Fatalf("void left %d withholdings", len(ws))
	}
	if b := e.bill(bill.ID); b.Status != "open" || !b.Balance.Equal(d("5550000")) {
		t.Fatalf("after void: %s %s", b.Status, b.Balance)
	}
	e.trialBalanceZero()
}

func TestWithholdOnOpeningBillNeedsABase(t *testing.T) {
	e := setup(t)
	bill := e.serviceBill()
	// An opening bill only knows what was still owed.
	if _, err := e.pool.Exec(e.ctx, `UPDATE purchase_bills SET is_opening = true, dpp = 0 WHERE id = $1`, bill.ID); err != nil {
		t.Fatal(err)
	}
	e.fails("invalid", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, e.payment(bill, "5450000", "")) })
	e.pay(e.payment(bill, "5450000", "5000000"))
	if b := e.bill(bill.ID); b.Status != "paid" {
		t.Fatalf("%s %s", b.Status, b.Balance)
	}
}

func TestSupplierInvoiceNumberRequired(t *testing.T) {
	e := setup(t)
	if _, err := e.pool.Exec(e.ctx, `UPDATE contacts SET requires_invoice_number = true WHERE id = $1`, e.sup); err != nil {
		t.Fatal(err)
	}
	bill := &purchases.Bill{SupplierID: e.sup, Date: day("2026-12-01"), SupplierInvoiceNumber: "  ", Lines: []purchases.BillLine{
		{AccountID: e.acctp("6-1002"), Qty: d("1"), UnitPrice: d("100000"), TaxIDs: []uuid.UUID{}}}}
	e.fails("invalid", func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, bill) })
	bill.SupplierInvoiceNumber = "INV-9"
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, bill) })
}
