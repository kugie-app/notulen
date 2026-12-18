package purchases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/assets"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	b    tenancy.Business
	sup  uuid.UUID
	wh   uuid.UUID
}

func setup(t *testing.T) *env {
	t.Helper()
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	for _, seed := range []func(context.Context, dbx.Querier, uuid.UUID) error{tax.Seed, items.Seed, inventory.Seed, assets.SeedCategories} {
		if err := seed(ctx, pool, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	e := &env{t: t, pool: pool, ctx: ctx, b: b}
	e.sup = e.supplier("PT Pemasok Jaya")
	wh, err := inventory.DefaultWarehouse(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	e.wh = wh
	return e
}

func d(s string) money.D { return money.MustParse(s) }

func day(s string) datex.Date {
	v, err := datex.Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}

func (e *env) supplier(name string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO contacts (business_id, code, name, is_supplier, purchase_transaction_code, payment_terms_days)
		VALUES ($1, $2, $3, true, '04', 30) RETURNING id`, e.b.ID, "V-"+uuid.NewString()[:8], name).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) item(typ string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO items (business_id, code, name, type, track_stock) VALUES ($1, $2, $3, $4, $4 = 'inventory') RETURNING id`,
		e.b.ID, "I-"+uuid.NewString()[:8], "Barang "+typ, typ).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) tax(code string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2`, e.b.ID, code).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) acct(code string) uuid.UUID { return testutil.Account(e.t, e.pool, e.b.ID, code) }
func (e *env) acctp(code string) *uuid.UUID {
	id := e.acct(code)
	return &id
}

// bal is debit minus credit on the account with code.
func (e *env) bal(code string) string { return testutil.Balance(e.t, e.pool, e.b.ID, e.acct(code)) }

func (e *env) eq(what, got, want string) {
	e.t.Helper()
	if d(got).Cmp(d(want)) != 0 {
		e.t.Errorf("%s = %s, want %s", what, got, want)
	}
}

func (e *env) do(fn func(tx pgx.Tx) error) {
	e.t.Helper()
	if err := dbx.WithTx(e.ctx, e.pool, fn); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) fails(code string, fn func(tx pgx.Tx) error) {
	e.t.Helper()
	err := dbx.WithTx(e.ctx, e.pool, fn)
	var he *httpjson.Error
	if !errors.As(err, &he) || he.Code != code {
		e.t.Fatalf("want error %s, got %v", code, err)
	}
}

func (e *env) trialBalanceZero() {
	e.t.Helper()
	var dr, cr money.D
	if err := e.pool.QueryRow(e.ctx, `SELECT COALESCE(sum(debit),0), COALESCE(sum(credit),0) FROM journal_lines WHERE business_id = $1`, e.b.ID).Scan(&dr, &cr); err != nil {
		e.t.Fatal(err)
	}
	if !dr.Equal(cr) {
		e.t.Fatalf("trial balance: debit %s credit %s", dr, cr)
	}
}

func (e *env) onHand(item uuid.UUID) (money.D, money.D) {
	q, v, err := inventory.OnHand(e.ctx, e.pool, item, e.wh)
	if err != nil {
		e.t.Fatal(err)
	}
	return q, v
}

func (e *env) grniMatchesLedger(asOf time.Time) {
	e.t.Helper()
	_, total, err := purchases.GRNI(e.ctx, e.pool, asOf)
	if err != nil {
		e.t.Fatal(err)
	}
	var ledger money.D
	if err := e.pool.QueryRow(e.ctx, `SELECT COALESCE(sum(l.credit - l.debit),0) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id
		WHERE l.business_id = $1 AND l.account_id = $2 AND j.date <= $3`, e.b.ID, e.acct("2-1001"), asOf).Scan(&ledger); err != nil {
		e.t.Fatal(err)
	}
	if !total.Equal(ledger) {
		e.t.Fatalf("GRNI report %s, GRNI account %s", total, ledger)
	}
}

func (e *env) apMatchesAgeing(asOf time.Time) {
	e.t.Helper()
	bills, err := purchases.APAgeing(e.ctx, e.pool, asOf, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	sum := money.Zero
	for _, b := range bills {
		sum = sum.Add(b.Balance)
	}
	if got := d(e.bal("2-1000")).Neg(); !got.Equal(sum) {
		e.t.Fatalf("AP ageing %s, AP account %s", sum, got)
	}
}

func TestOrderReceiptBillPaymentWithPPh23(t *testing.T) {
	e := setup(t)
	goods := e.item("inventory")
	ppn, pph := e.tax("PPN12"), e.tax("PPH23-KONSULTAN")

	o := purchases.Order{SupplierID: e.sup, Date: day("2026-12-01"), TransactionCode: "04", Lines: []purchases.OrderLine{
		{ItemID: &goods, Qty: d("10"), UnitPrice: d("100000"), TaxIDs: []uuid.UUID{ppn}}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveOrder(e.ctx, tx, &o) })
	if !o.DPP.Equal(d("1000000")) || !o.PPN.Equal(d("110000")) || !o.Lines[0].UnitCost.Equal(d("100000")) {
		t.Fatalf("order totals: %+v", o)
	}

	// Receive 6 of 10.
	r := purchases.Receipt{SupplierID: e.sup, Date: day("2026-12-03"), OrderID: &o.ID, Lines: []purchases.ReceiptLine{{OrderLineID: &o.Lines[0].ID, Qty: d("6")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveReceipt(e.ctx, tx, &r) })
	e.eq("inventory", e.bal("1-1300"), "600000")
	e.eq("grni", e.bal("2-1001"), "-600000")
	qty, val := e.onHand(goods)
	e.eq("stock qty", qty.String(), "6")
	e.eq("stock value", val.String(), "600000")
	// Over-receipt is refused.
	e.fails("invalid", func(tx pgx.Tx) error {
		x := purchases.Receipt{SupplierID: e.sup, Date: day("2026-12-03"), Lines: []purchases.ReceiptLine{{OrderLineID: &o.Lines[0].ID, Qty: d("5")}}}
		return purchases.SaveReceipt(e.ctx, tx, &x)
	})

	// Bill the 6 received at 110.000 (price went up) plus a consulting fee with PPh 23.
	bill := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-05"), SupplierInvoiceNumber: "INV-778", TaxInvoiceNumber: "04002600000012345",
		TaxInvoiceDate: day("2026-12-05"), Lines: []purchases.BillLine{
			{ReceiptLineID: &r.Lines[0].ID, UnitPrice: d("110000")},
			{AccountID: e.acctp("6-1007"), Description: "Jasa konsultasi", Qty: d("1"), UnitPrice: d("1000000"), TaxIDs: []uuid.UUID{ppn, pph}},
		}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	if !bill.Lines[0].Qty.Equal(d("6")) || !bill.Total.Equal(d("1842600")) || !bill.AmountDue.Equal(d("1822600")) || !bill.Withholding.Equal(d("20000")) {
		t.Fatalf("bill: qty %s total %s due %s wh %s", bill.Lines[0].Qty, bill.Total, bill.AmountDue, bill.Withholding)
	}
	if bill.DueDate.Format("2006-01-02") != "2027-01-04" {
		t.Errorf("due date from supplier terms: %s", bill.DueDate.Format("2006-01-02"))
	}
	e.eq("grni cleared", e.bal("2-1001"), "0")
	e.eq("price variance to cogs", e.bal("5-1000"), "60000")
	e.eq("ppn masukan", e.bal("1-1500"), "182600")
	e.eq("professional fees", e.bal("6-1007"), "1000000")
	e.eq("ap", e.bal("2-1000"), "-1822600")
	e.eq("pph 23 payable", e.bal("2-1303"), "-20000")
	e.eq("stock value unchanged", e.bal("1-1300"), "600000")
	if len(bill.Withholdings) != 1 || bill.Withholdings[0].ObjectCode != tax.ObjectCodeJasaKonsultan || !bill.Withholdings[0].Base.Equal(d("1000000")) {
		t.Fatalf("withholding: %+v", bill.Withholdings)
	}
	e.do(func(tx pgx.Tx) error {
		return purchases.SetWithholdingSlip(e.ctx, tx, bill.Withholdings[0].ID, "BP-0001", day("2026-12-05"))
	})
	got, err := purchases.GetOrder(e.ctx, e.pool, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "partial" || !got.Lines[0].QtyReceived.Equal(d("6")) || !got.Lines[0].QtyBilled.Equal(d("6")) {
		t.Fatalf("order after bill: %s %+v", got.Status, got.Lines[0])
	}
	rec, _ := purchases.GetReceipt(e.ctx, e.pool, r.ID)
	if rec.Status != "billed" {
		t.Fatalf("receipt status %s", rec.Status)
	}
	// A billed receipt can't be voided.
	e.fails("receipt_billed", func(tx pgx.Tx) error { return purchases.VoidReceipt(e.ctx, tx, r.ID) })

	// Pay the bill in full: AP clears, the PPh stays payable to the state.
	p := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-20"), AccountID: e.acct("1-1101"), Amount: d("1822600"),
		Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("1822600")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
	e.eq("ap cleared", e.bal("2-1000"), "0")
	e.eq("bank", e.bal("1-1101"), "-1822600")
	e.eq("pph 23 payable", e.bal("2-1303"), "-20000")
	got2, _ := purchases.GetBill(e.ctx, e.pool, bill.ID)
	if got2.Status != "paid" || !got2.Balance.IsZero() || got2.Withholdings[0].SlipNumber != "BP-0001" {
		t.Fatalf("bill after payment: %s %s %+v", got2.Status, got2.Balance, got2.Withholdings)
	}
	// A bill with payments can't be voided.
	e.fails("bill_has_payments", func(tx pgx.Tx) error { return purchases.VoidBill(e.ctx, tx, bill.ID) })
	// Overpaying a bill is refused.
	e.fails("bill_overpaid", func(tx pgx.Tx) error {
		x := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-21"), AccountID: e.acct("1-1101"), Amount: d("1"),
			Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("1")}}}
		return purchases.SavePayment(e.ctx, tx, &x)
	})
	ws, err := purchases.Withholdings(e.ctx, e.pool, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), tax.ObjectCodeJasaKonsultan)
	if err != nil || len(ws) != 1 || !ws[0].Amount.Equal(d("20000")) {
		t.Fatalf("withholding list: %v %+v", err, ws)
	}
	e.grniMatchesLedger(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	e.apMatchesAgeing(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	e.trialBalanceZero()
}

func TestBillWithoutReceiptReceivesStock(t *testing.T) {
	e := setup(t)
	goods := e.item("inventory")
	bill := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-02"), Lines: []purchases.BillLine{{ItemID: &goods, Qty: d("5"), UnitPrice: d("20000"), TaxIDs: []uuid.UUID{e.tax("PPN12")}}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	qty, val := e.onHand(goods)
	e.eq("qty", qty.String(), "5")
	e.eq("value", val.String(), "100000")
	e.eq("inventory", e.bal("1-1300"), "100000")
	e.eq("ppn in", e.bal("1-1500"), "11000")
	e.eq("ap", e.bal("2-1000"), "-111000")
	e.eq("grni untouched", e.bal("2-1001"), "0")
	// Voiding takes the stock back out.
	e.do(func(tx pgx.Tx) error { return purchases.VoidBill(e.ctx, tx, bill.ID) })
	qty, _ = e.onHand(goods)
	e.eq("qty after void", qty.String(), "0")
	e.eq("inventory after void", e.bal("1-1300"), "0")
	e.eq("ap after void", e.bal("2-1000"), "0")
	e.trialBalanceZero()
}

func TestNonCreditablePPNIsCapitalised(t *testing.T) {
	e := setup(t)
	goods := e.item("inventory")
	f := false
	ppn := e.tax("PPN12")
	bill := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-02"), PPNCreditable: &f, Lines: []purchases.BillLine{
		{ItemID: &goods, Qty: d("2"), UnitPrice: d("50000"), TaxIDs: []uuid.UUID{ppn}},
		{AccountID: e.acctp("6-1002"), Description: "Listrik", Qty: d("1"), UnitPrice: d("1000000"), TaxIDs: []uuid.UUID{ppn}},
	}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	e.eq("ppn in", e.bal("1-1500"), "0")
	e.eq("inventory incl ppn", e.bal("1-1300"), "111000")
	e.eq("utilities incl ppn", e.bal("6-1002"), "1110000")
	e.eq("ap", e.bal("2-1000"), "-1221000")
	_, val := e.onHand(goods)
	e.eq("stock value incl ppn", val.String(), "111000")
	// The NON_CREDITABLE transaction type forces it too.
	b2 := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-03"), TransactionType: "NON_CREDITABLE", Lines: []purchases.BillLine{
		{AccountID: e.acctp("6-1002"), Qty: d("1"), UnitPrice: d("100000"), TaxIDs: []uuid.UUID{ppn}}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &b2) })
	if *b2.PPNCreditable {
		t.Fatal("NON_CREDITABLE bill marked creditable")
	}
	e.eq("ppn in still zero", e.bal("1-1500"), "0")
	e.trialBalanceZero()
}

func TestServiceBillWithholding(t *testing.T) {
	e := setup(t)
	svc := e.item("service")
	bill := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-10"), Lines: []purchases.BillLine{
		{ItemID: &svc, Qty: d("1"), UnitPrice: d("5000000"), TaxIDs: []uuid.UUID{e.tax("PPN12"), e.tax("PPH23-TEKNIK")}}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	// DPP 5.000.000, PPN 550.000 (code 04), PPh 23 2% = 100.000.
	e.eq("expense", e.bal("6-1099"), "5000000")
	e.eq("ppn in", e.bal("1-1500"), "550000")
	e.eq("pph23 payable", e.bal("2-1303"), "-100000")
	e.eq("ap", e.bal("2-1000"), "-5450000")
	var n int
	var amount money.D
	var code string
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*), max(amount), max(object_code) FROM purchase_withholdings WHERE bill_id = $1`, bill.ID).Scan(&n, &amount, &code); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !amount.Equal(d("100000")) || code != tax.ObjectCodeJasaTeknik {
		t.Fatalf("withholding row: %d %s %s", n, amount, code)
	}
	e.trialBalanceZero()
}

func TestAssetLineCreatesFixedAsset(t *testing.T) {
	e := setup(t)
	cats, err := sqlc.New(e.pool).ListAssetCategories(e.ctx, e.b.ID)
	if err != nil {
		t.Fatal(err)
	}
	var cat uuid.UUID
	for _, c := range cats {
		if c.Name == "Peralatan Kantor" {
			cat = c.ID
		}
	}
	bill := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-04"), Lines: []purchases.BillLine{
		{AssetCategoryID: &cat, AssetName: "Laptop kantor", Qty: d("1"), UnitPrice: d("15000000"), TaxIDs: []uuid.UUID{e.tax("PPN12")}}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	if bill.Lines[0].AssetID == nil || bill.Lines[0].LineType != purchases.LineAsset {
		t.Fatalf("no asset on line: %+v", bill.Lines[0])
	}
	a, err := sqlc.New(e.pool).GetFixedAsset(e.ctx, sqlc.GetFixedAssetParams{BusinessID: e.b.ID, ID: *bill.Lines[0].AssetID})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Cost.Equal(d("15000000")) || a.AcquisitionMode != "paid_elsewhere" || a.Name != "Laptop kantor" {
		t.Fatalf("asset: %s %s %s", a.Cost, a.AcquisitionMode, a.Name)
	}
	e.eq("asset account once", e.bal("1-2004"), "15000000")
	e.eq("ap", e.bal("2-1000"), "-16650000")
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM journal_entries WHERE business_id = $1 AND source_type = $2`, e.b.ID, assets.SourceAcquisition).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("asset module posted %d acquisition entries", n)
	}
	// Editing the bill replaces the asset; voiding removes it.
	bill.Lines[0].UnitPrice = d("14000000")
	bill.Lines[0].AssetID = nil
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	e.eq("asset account after edit", e.bal("1-2004"), "14000000")
	var count int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM fixed_assets WHERE business_id = $1`, e.b.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("assets after edit: %d", count)
	}
	e.do(func(tx pgx.Tx) error { return purchases.VoidBill(e.ctx, tx, bill.ID) })
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM fixed_assets WHERE business_id = $1`, e.b.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("assets after void: %d", count)
	}
	e.trialBalanceZero()
}

func (e *env) simpleBill(date string, amount string) purchases.Bill {
	e.t.Helper()
	bill := purchases.Bill{SupplierID: e.sup, Date: day(date), Lines: []purchases.BillLine{
		{AccountID: e.acctp("6-1001"), Description: "Sewa", Qty: d("1"), UnitPrice: d(amount)}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	return bill
}

func TestGiroPaymentAndClearing(t *testing.T) {
	e := setup(t)
	bill := e.simpleBill("2026-12-01", "3000000")
	p := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-05"), AccountID: e.acct("1-1101"), Method: "giro", GiroNumber: "GR-123456",
		GiroDueDate: day("2026-12-20"), Amount: d("3000000"), BankCharges: d("5000"), Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("3000000")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
	e.eq("ap", e.bal("2-1000"), "0")
	e.eq("giro payable", e.bal("2-1002"), "-3000000")
	e.eq("bank only charges", e.bal("1-1101"), "-5000")
	e.eq("bank charges", e.bal("8-1000"), "5000")
	// Clear the giro.
	e.do(func(tx pgx.Tx) error { return purchases.ClearGiro(e.ctx, tx, p.ID, day("2026-12-20").Time, false) })
	e.eq("giro payable cleared", e.bal("2-1002"), "0")
	e.eq("bank", e.bal("1-1101"), "-3005000")
	e.fails("giro_cleared", func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
	// Undo clearing, then void the payment.
	e.do(func(tx pgx.Tx) error { return purchases.ClearGiro(e.ctx, tx, p.ID, time.Time{}, true) })
	e.eq("giro payable again", e.bal("2-1002"), "-3000000")
	e.do(func(tx pgx.Tx) error { return purchases.VoidPayment(e.ctx, tx, p.ID) })
	e.eq("ap reopened", e.bal("2-1000"), "-3000000")
	e.eq("giro payable after void", e.bal("2-1002"), "0")
	got, _ := purchases.GetBill(e.ctx, e.pool, bill.ID)
	if got.Status != "open" || !got.Balance.Equal(d("3000000")) {
		t.Fatalf("bill after void: %s %s", got.Status, got.Balance)
	}
	e.trialBalanceZero()
}

func TestOverpaymentDepositAndApplication(t *testing.T) {
	e := setup(t)
	b1 := e.simpleBill("2026-12-01", "1000000")
	b2 := e.simpleBill("2026-12-02", "700000")
	p := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-05"), AccountID: e.acct("1-1001"), Method: "cash", Amount: d("1500000"),
		Allocations: []purchases.Allocation{{BillID: b1.ID, Amount: d("990000"), Discount: d("10000")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
	if p.DepositID == nil || !p.Overpayment.Equal(d("510000")) {
		t.Fatalf("overpayment: %+v", p)
	}
	e.eq("deposit", e.bal("1-1400"), "510000")
	e.eq("discount", e.bal("5-1100"), "-10000")
	e.eq("ap", e.bal("2-1000"), "-700000")
	// Apply the credit to the second bill.
	e.do(func(tx pgx.Tx) error {
		_, err := purchases.ApplyDeposit(e.ctx, tx, *p.DepositID, b2.ID, day("2026-12-06").Time, d("510000"))
		return err
	})
	e.eq("deposit used", e.bal("1-1400"), "0")
	e.eq("ap after deposit", e.bal("2-1000"), "-190000")
	e.fails("deposit_applied", func(tx pgx.Tx) error { return purchases.VoidPayment(e.ctx, tx, p.ID) })
	// A separate down payment.
	acct := e.acct("1-1101")
	dep := purchases.Deposit{SupplierID: e.sup, Date: day("2026-12-07"), AccountID: &acct, Amount: d("190000")}
	e.do(func(tx pgx.Tx) error { return purchases.CreateDeposit(e.ctx, tx, &dep) })
	e.do(func(tx pgx.Tx) error {
		_, err := purchases.ApplyDeposit(e.ctx, tx, dep.ID, b2.ID, day("2026-12-07").Time, d("190000"))
		return err
	})
	got, _ := purchases.GetBill(e.ctx, e.pool, b2.ID)
	if got.Status != "paid" {
		t.Fatalf("bill 2: %s %s", got.Status, got.Balance)
	}
	e.eq("ap zero", e.bal("2-1000"), "0")
	e.apMatchesAgeing(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	e.trialBalanceZero()
}

func TestReturnToSupplier(t *testing.T) {
	e := setup(t)
	goods := e.item("inventory")
	bill := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-01"), Lines: []purchases.BillLine{
		{ItemID: &goods, Qty: d("10"), UnitPrice: d("10000"), TaxIDs: []uuid.UUID{e.tax("PPN12")}}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	e.eq("ap", e.bal("2-1000"), "-111000")
	ret := purchases.Return{BillID: bill.ID, Date: day("2026-12-04"), ReturnNoteNumber: "NR-01", Lines: []purchases.ReturnLine{{BillLineID: bill.Lines[0].ID, Qty: d("4")}}}
	e.do(func(tx pgx.Tx) error { return purchases.CreateReturn(e.ctx, tx, &ret) })
	if !ret.Total.Equal(d("44400")) || !ret.AppliedToBill.Equal(d("44400")) {
		t.Fatalf("return: %+v", ret)
	}
	e.eq("ap", e.bal("2-1000"), "-66600")
	e.eq("inventory", e.bal("1-1300"), "60000")
	e.eq("ppn in", e.bal("1-1500"), "6600")
	qty, _ := e.onHand(goods)
	e.eq("stock", qty.String(), "6")
	got, _ := purchases.GetBill(e.ctx, e.pool, bill.ID)
	if !got.Balance.Equal(d("66600")) || !got.Lines[0].QtyReturned.Equal(d("4")) {
		t.Fatalf("bill after return: %s %s", got.Balance, got.Lines[0].QtyReturned)
	}
	// Can't return more than billed.
	e.fails("invalid", func(tx pgx.Tx) error {
		x := purchases.Return{BillID: bill.ID, Date: day("2026-12-04"), Lines: []purchases.ReturnLine{{BillLineID: bill.Lines[0].ID, Qty: d("7")}}}
		return purchases.CreateReturn(e.ctx, tx, &x)
	})
	// A bill with returns can't be edited.
	e.fails("bill_has_returns", func(tx pgx.Tx) error { b := got; return purchases.SaveBill(e.ctx, tx, &b) })
	// Pay the rest, then return 2 more: the excess becomes a supplier credit.
	p := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-05"), AccountID: e.acct("1-1101"), Amount: d("66600"),
		Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("66600")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
	ret2 := purchases.Return{BillID: bill.ID, Date: day("2026-12-06"), Lines: []purchases.ReturnLine{{BillLineID: bill.Lines[0].ID, Qty: d("2")}}}
	e.do(func(tx pgx.Tx) error { return purchases.CreateReturn(e.ctx, tx, &ret2) })
	if ret2.DepositID == nil || !ret2.AppliedToBill.IsZero() {
		t.Fatalf("return 2: %+v", ret2)
	}
	e.eq("supplier credit", e.bal("1-1400"), "22200")
	e.eq("ap stays zero", e.bal("2-1000"), "0")
	// Void the second return.
	e.do(func(tx pgx.Tx) error { return purchases.VoidReturn(e.ctx, tx, ret2.ID) })
	e.eq("credit gone", e.bal("1-1400"), "0")
	qty, _ = e.onHand(goods)
	e.eq("stock back", qty.String(), "6")
	e.trialBalanceZero()
}

func TestBillRepostOnEdit(t *testing.T) {
	e := setup(t)
	bill := e.simpleBill("2026-12-01", "1000000")
	e.eq("rent", e.bal("6-1001"), "1000000")
	bill.Lines = []purchases.BillLine{{AccountID: e.acctp("6-1001"), Description: "Sewa", Qty: d("1"), UnitPrice: d("1250000")},
		{AccountID: e.acctp("6-1004"), Description: "Transport", Qty: d("1"), UnitPrice: d("50000")}}
	bill.Date = day("2026-12-02")
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	e.eq("rent after edit", e.bal("6-1001"), "1250000")
	e.eq("transport", e.bal("6-1004"), "50000")
	e.eq("ap after edit", e.bal("2-1000"), "-1300000")
	var live, reversed int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FILTER (WHERE reversed_by IS NULL AND reversal_of IS NULL), count(*) FILTER (WHERE reversal_of IS NOT NULL)
		FROM journal_entries WHERE business_id = $1 AND source_type = 'purchase_bill' AND source_id = $2`, e.b.ID, bill.ID).Scan(&live, &reversed); err != nil {
		t.Fatal(err)
	}
	if live != 1 || reversed != 1 {
		t.Fatalf("entries: live %d reversals %d", live, reversed)
	}
	// Partly paid bill can be edited down only to what was paid.
	p := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-03"), AccountID: e.acct("1-1101"), Amount: d("1000000"),
		Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("1000000")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
	bill.Lines = bill.Lines[:1]
	bill.Lines[0].UnitPrice = d("900000")
	e.fails("bill_overpaid", func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	e.trialBalanceZero()
}

func TestLockDate(t *testing.T) {
	e := setup(t)
	bill := e.simpleBill("2026-11-20", "500000")
	lock := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	e.b.LockDate = &lock
	e.ctx = tenancy.With(e.ctx, e.b)
	e.fails("period_locked", func(tx pgx.Tx) error {
		x := purchases.Bill{SupplierID: e.sup, Date: day("2026-11-25"), Lines: []purchases.BillLine{{AccountID: e.acctp("6-1001"), Qty: d("1"), UnitPrice: d("1")}}}
		return purchases.SaveBill(e.ctx, tx, &x)
	})
	// Moving a locked bill into an open period is refused too.
	bill.Date = day("2026-12-05")
	e.fails("period_locked", func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &bill) })
	e.fails("period_locked", func(tx pgx.Tx) error { return purchases.VoidBill(e.ctx, tx, bill.ID) })
	e.fails("period_locked", func(tx pgx.Tx) error {
		p := purchases.Payment{SupplierID: e.sup, Date: day("2026-11-30"), AccountID: e.acct("1-1101"), Amount: d("1"),
			Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("1")}}}
		return purchases.SavePayment(e.ctx, tx, &p)
	})
	// After the lock date it works.
	p := purchases.Payment{SupplierID: e.sup, Date: day("2026-12-01"), AccountID: e.acct("1-1101"), Amount: d("500000"),
		Allocations: []purchases.Allocation{{BillID: bill.ID, Amount: d("500000")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SavePayment(e.ctx, tx, &p) })
}

func TestGRNIReportEqualsAccount(t *testing.T) {
	e := setup(t)
	a, b := e.item("inventory"), e.item("inventory")
	r := purchases.Receipt{SupplierID: e.sup, Date: day("2026-12-01"), Lines: []purchases.ReceiptLine{
		{ItemID: a, Qty: d("3"), UnitCost: d("33333.3333")}, {ItemID: b, Qty: d("7"), UnitCost: d("15000")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveReceipt(e.ctx, tx, &r) })
	other := e.supplier("CV Lain")
	r2 := purchases.Receipt{SupplierID: other, Date: day("2026-12-02"), Lines: []purchases.ReceiptLine{{ItemID: a, Qty: d("1"), UnitCost: d("40000")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveReceipt(e.ctx, tx, &r2) })
	// Bill 1 of 3 and 7 of 7, in two bills.
	b1 := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-05"), Lines: []purchases.BillLine{{ReceiptLineID: &r.Lines[0].ID, Qty: d("1")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &b1) })
	b2 := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-10"), Lines: []purchases.BillLine{{ReceiptLineID: &r.Lines[1].ID}, {ReceiptLineID: &r.Lines[0].ID, Qty: d("1")}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &b2) })
	for _, s := range []string{"2026-12-01", "2026-12-04", "2026-12-07", "2026-12-31"} {
		e.grniMatchesLedger(day(s).Time)
	}
	lines, total, err := purchases.GRNI(e.ctx, e.pool, day("2026-12-31").Time)
	if err != nil {
		t.Fatal(err)
	}
	// Left: 1 unit of a from r (the last third, 33.333,34) and r2 (40.000).
	if len(lines) != 2 || !total.Equal(d("73333.34")) {
		t.Fatalf("grni: %s %+v", total, lines)
	}
	// Billing the rest empties it exactly despite rounding.
	b3 := purchases.Bill{SupplierID: e.sup, Date: day("2026-12-12"), Lines: []purchases.BillLine{{ReceiptLineID: &r.Lines[0].ID}}}
	e.do(func(tx pgx.Tx) error { return purchases.SaveBill(e.ctx, tx, &b3) })
	_, total, _ = purchases.GRNI(e.ctx, e.pool, day("2026-12-31").Time)
	e.eq("grni left", total.String(), "40000")
	e.grniMatchesLedger(day("2026-12-31").Time)
	// Voiding a bill puts the receipt value back into GRNI.
	e.do(func(tx pgx.Tx) error { return purchases.VoidBill(e.ctx, tx, b2.ID) })
	e.grniMatchesLedger(day("2026-12-31").Time)
	e.trialBalanceZero()
}

func TestInvoiceExchange(t *testing.T) {
	e := setup(t)
	b1 := e.simpleBill("2026-12-01", "100000")
	b2 := e.simpleBill("2026-12-02", "200000")
	x := purchases.Exchange{SupplierID: e.sup, Date: day("2026-12-10"), PlannedPaymentDate: day("2026-12-24"), BillIDs: []uuid.UUID{b1.ID, b2.ID}}
	before := e.bal("2-1000")
	e.do(func(tx pgx.Tx) error { return purchases.SaveExchange(e.ctx, tx, &x) })
	e.eq("no ledger effect", e.bal("2-1000"), before)
	got, err := purchases.GetExchange(e.ctx, e.pool, x.ID)
	if err != nil || len(got.Bills) != 2 || !got.Total.Equal(d("300000")) || got.AllPaid {
		t.Fatalf("exchange: %v %+v", err, got)
	}
	e.do(func(tx pgx.Tx) error { return purchases.SetExchangeStatus(e.ctx, tx, x.ID, "scheduled", datex.Date{}) })
	got, _ = purchases.GetExchange(e.ctx, e.pool, x.ID)
	if got.Status != "scheduled" || got.PlannedPaymentDate.Format("2006-01-02") != "2026-12-24" {
		t.Fatalf("status: %+v", got)
	}
}
