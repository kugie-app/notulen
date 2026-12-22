package sales_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

// fx is a business with a customer, items, stock and taxes for sales tests.
type fx struct {
	t        *testing.T
	c        *apitest.Client
	customer string
	ppn      string
	kopi     string // stocked, FIFO, 24 @ 30.000 then 10 @ 35.000
	jasa     string // service
	wh       string
}

func setup(t *testing.T) *fx {
	t.Helper()
	c := apitest.New(t)
	f := &fx{t: t, c: c}
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	for _, x := range taxes {
		if x.Code == "PPN12" {
			f.ppn = x.ID
		}
	}
	var units []struct{ ID, Code string }
	c.Do("GET", c.B("/units"), nil, &units)
	pcs := ""
	for _, u := range units {
		if u.Code == "PCS" {
			pcs = u.ID
		}
	}
	var whs []struct{ ID string }
	c.Do("GET", c.B("/warehouses"), nil, &whs)
	f.wh = whs[0].ID
	var it struct{ ID string }
	c.Do("POST", c.B("/items"), map[string]any{"name": "Kopi Bubuk 250g", "unit_id": pcs, "sell_price": "45000", "sales_tax_id": f.ppn, "costing_method": "fifo"}, &it)
	f.kopi = it.ID
	c.Do("POST", c.B("/items"), map[string]any{"name": "Jasa Instalasi", "type": "service"}, &it)
	f.jasa = it.ID
	for _, l := range [][2]string{{"24", "30000"}, {"10", "35000"}} {
		c.Do("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-11-01", "warehouse_id": f.wh, "reason": "Saldo awal",
			"lines": []map[string]any{{"item_id": f.kopi, "qty": l[0], "unit_cost": l[1]}}}, nil)
	}
	var cust struct {
		ID        string
		SalesCode string `json:"sales_transaction_code"`
	}
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Maju Jaya", "is_customer": true, "tax_id_number": "01.234.567.8-901.000",
		"emails": []string{"ap@maju.test"}}, &cust)
	if cust.SalesCode != "04" {
		t.Fatalf("customer sales code %q", cust.SalesCode)
	}
	f.customer = cust.ID
	return f
}

type invoice struct {
	ID              string
	Number          string
	State           string
	Status          string
	DPP             money.D `json:"dpp"`
	OtherDPP        money.D `json:"other_dpp"`
	PPN             money.D `json:"ppn"`
	Total           money.D `json:"total"`
	Subtotal        money.D `json:"subtotal"`
	DiscountTotal   money.D `json:"discount_total"`
	PaidAmount      money.D `json:"paid_amount"`
	Balance         money.D `json:"balance"`
	TransactionCode string  `json:"transaction_code"`
	PublicURL       string  `json:"public_url"`
	Lines           []struct {
		ID   string
		DPP  money.D `json:"dpp"`
		PPN  money.D `json:"ppn"`
		Cost money.D `json:"cost"`
	}
}

func eq(t *testing.T, what string, got money.D, want string) {
	t.Helper()
	if !got.Equal(money.MustParse(want)) {
		t.Fatalf("%s = %s, want %s", what, got, want)
	}
}

func (f *fx) line(item, qty, price string) map[string]any {
	l := map[string]any{"qty": qty, "unit_price": price, "tax_ids": []string{f.ppn}}
	if item != "" {
		l["item_id"] = item
	} else {
		l["description"] = "Jasa konsultasi"
	}
	return l
}

func (f *fx) invoice(body map[string]any) invoice {
	f.t.Helper()
	body["contact_id"] = f.customer
	if body["date"] == nil {
		body["date"] = "2026-12-01"
	}
	if body["due_date"] == nil {
		body["due_date"] = "2027-03-01"
	}
	var inv invoice
	f.c.Do("POST", f.c.B("/sales/invoices"), body, &inv)
	return inv
}

// balance is debit − credit on an account code.
func (f *fx) balance(code string) money.D {
	f.t.Helper()
	var s money.D
	if err := f.c.Deps.Pool.QueryRow(context.Background(), `SELECT COALESCE(sum(l.debit - l.credit), 0) FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND a.code = $2`, f.c.BusinessID, code).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// sourceBalanced checks the source's journal lines balance and returns the
// total debit.
func (f *fx) sourceDebit(sourceID string) money.D {
	f.t.Helper()
	var dr, cr money.D
	if err := f.c.Deps.Pool.QueryRow(context.Background(), `SELECT COALESCE(sum(l.debit), 0), COALESCE(sum(l.credit), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.business_id = $1 AND e.source_id = $2`, f.c.BusinessID, sourceID).Scan(&dr, &cr); err != nil {
		f.t.Fatal(err)
	}
	if !dr.Equal(cr) {
		f.t.Fatalf("source %s unbalanced: %s / %s", sourceID, dr, cr)
	}
	return dr
}

func (f *fx) trialBalanceZero() {
	f.t.Helper()
	var net money.D
	if err := f.c.Deps.Pool.QueryRow(context.Background(), `SELECT COALESCE(sum(debit - credit), 0) FROM journal_lines WHERE business_id = $1`, f.c.BusinessID).Scan(&net); err != nil {
		f.t.Fatal(err)
	}
	eq(f.t, "trial balance", net, "0")
}

func TestCode04InvoiceInclusiveAndDiscount(t *testing.T) {
	f := setup(t)
	// Code 04: DPP nilai lain 11/12, PPN 12% = effective 11%.
	inv := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000000")}})
	if inv.State != "posted" || inv.Status != "unpaid" || inv.TransactionCode != "04" || inv.PublicURL == "" {
		t.Fatalf("invoice: %+v", inv)
	}
	eq(t, "dpp", inv.DPP, "1000000")
	eq(t, "other dpp", inv.OtherDPP, "916666")
	eq(t, "ppn", inv.PPN, "110000")
	eq(t, "total", inv.Total, "1110000")
	eq(t, "journal", f.sourceDebit(inv.ID), "1110000")
	eq(t, "AR", f.balance("1-1200"), "1110000")
	eq(t, "PPN out", f.balance("2-1300"), "-110000")
	eq(t, "revenue", f.balance("4-1000").Add(f.balance("4-1001")), "-1000000")

	// Prices include tax: 1.110.000 gross → DPP 1.000.000, PPN 110.000.
	inc := f.invoice(map[string]any{"prices_include_tax": true, "lines": []any{f.line("", "1", "1110000")}})
	eq(t, "inclusive dpp", inc.DPP, "1000000")
	eq(t, "inclusive ppn", inc.PPN, "110000")
	eq(t, "inclusive total", inc.Total, "1110000")
	f.sourceDebit(inc.ID)

	// Document discount 10%: revenue at list price, discount debited.
	before := f.balance("4-1100")
	disc := f.invoice(map[string]any{"discount": map[string]any{"percent": "10"}, "lines": []any{f.line("", "2", "500000")}})
	eq(t, "discount dpp", disc.DPP, "900000")
	eq(t, "discount ppn", disc.PPN, "99000")
	eq(t, "discount total", disc.Total, "999000")
	eq(t, "sales discount", f.balance("4-1100").Sub(before), "100000")
	f.sourceDebit(disc.ID)

	// PDF renders.
	st, body := f.c.Raw("GET", f.c.B("/sales/invoices/"+inv.ID+"/pdf"), nil)
	if st != 200 || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("pdf: %d", st)
	}
	f.trialBalanceZero()
}

func TestStockInvoiceWithoutDeliveryPostsFIFOCost(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line(f.kopi, "30", "45000")}})
	eq(t, "cost", inv.Lines[0].Cost, "930000") // 24 × 30.000 + 6 × 35.000
	eq(t, "COGS", f.balance("5-1000"), "930000")
	eq(t, "inventory", f.balance("1-1300"), "140000") // 1.070.000 received − 930.000
	f.trialBalanceZero()

	// Return 10: restock at the original cost of the units sold (FIFO
	// average of this invoice's issue: 930.000 / 30 = 31.000).
	var ret struct {
		ID       string
		DPP      money.D `json:"dpp"`
		PPN      money.D `json:"ppn"`
		Total    money.D `json:"total"`
		ARAmount money.D `json:"ar_amount"`
	}
	f.c.Do("POST", f.c.B("/sales/returns"), map[string]any{"invoice_id": inv.ID, "date": "2026-12-05", "reason": "Rusak",
		"items": []map[string]any{{"invoice_line_id": inv.Lines[0].ID, "qty": "10"}}}, &ret)
	eq(t, "return dpp", ret.DPP, "450000")
	eq(t, "return ppn", ret.PPN, "49500")
	eq(t, "return AR", ret.ARAmount, "499500")
	eq(t, "COGS after return", f.balance("5-1000"), "620000")
	eq(t, "sales return", f.balance("4-1200"), "450000")
	var got invoice
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	eq(t, "balance after return", got.Balance, inv.Total.Sub(money.MustParse("499500")).String())
	// Editing is blocked while a return exists; void the return then edit.
	if st, _ := f.c.Raw("PUT", f.c.B("/sales/invoices/"+inv.ID), map[string]any{"contact_id": f.customer, "date": "2026-12-01",
		"lines": []any{f.line(f.kopi, "20", "45000")}}); st != 409 {
		t.Fatalf("edit with return: %d", st)
	}
	f.c.Do("POST", f.c.B("/sales/returns/"+ret.ID+"/void"), nil, nil)
	eq(t, "COGS after void return", f.balance("5-1000"), "930000")

	// Edit reposts: 20 units now.
	var ed invoice
	f.c.Do("PUT", f.c.B("/sales/invoices/"+inv.ID), map[string]any{"contact_id": f.customer, "date": "2026-12-01",
		"lines": []any{f.line(f.kopi, "20", "45000")}}, &ed)
	eq(t, "edited dpp", ed.DPP, "900000")
	eq(t, "COGS after edit", f.balance("5-1000"), "600000") // 20 × 30.000
	eq(t, "AR after edit", f.balance("1-1200"), ed.Total.String())
	f.trialBalanceZero()
}

func TestOrderDeliveryInvoicePartials(t *testing.T) {
	f := setup(t)
	var ord struct {
		ID    string
		Lines []struct{ ID string }
	}
	f.c.Do("POST", f.c.B("/sales/orders"), map[string]any{"contact_id": f.customer, "date": "2026-12-01",
		"lines": []any{f.line(f.kopi, "10", "45000"), f.line(f.jasa, "1", "200000")}}, &ord)
	kopiLine := ord.Lines[0].ID
	var del struct {
		ID    string
		Lines []struct {
			ID   string
			Cost money.D `json:"cost"`
		}
	}
	f.c.Do("POST", f.c.B("/sales/orders/"+ord.ID+"/delivery"), map[string]any{"date": "2026-12-02",
		"lines": []map[string]any{{"source_line_id": kopiLine, "qty": "4"}}}, &del)
	eq(t, "delivery cost", del.Lines[0].Cost, "120000")
	eq(t, "COGS at delivery", f.balance("5-1000"), "120000")
	if st, _ := f.c.Raw("POST", f.c.B("/sales/orders/"+ord.ID+"/delivery"), map[string]any{"date": "2026-12-02",
		"lines": []map[string]any{{"source_line_id": kopiLine, "qty": "7"}}}); st != 422 {
		t.Fatalf("over-delivery: %d", st)
	}
	// Invoice the delivery: revenue only, COGS stays.
	var inv invoice
	f.c.Do("POST", f.c.B("/sales/deliveries/"+del.ID+"/invoice"), map[string]any{"date": "2026-12-03"}, &inv)
	eq(t, "invoice from delivery dpp", inv.DPP, "180000")
	eq(t, "COGS unchanged", f.balance("5-1000"), "120000")
	if st, _ := f.c.Raw("POST", f.c.B("/sales/deliveries/"+del.ID+"/invoice"), map[string]any{"date": "2026-12-03"}); st != 409 {
		t.Fatalf("delivery invoiced twice: %d", st)
	}
	// Invoice the rest of the order directly (6 kopi + the service): stock
	// goes out with the invoice.
	var rest invoice
	f.c.Do("POST", f.c.B("/sales/orders/"+ord.ID+"/invoice"), map[string]any{"date": "2026-12-04"}, &rest)
	eq(t, "rest dpp", rest.DPP, "470000") // 6 × 45.000 + 200.000
	eq(t, "COGS total", f.balance("5-1000"), "300000")
	var o struct{ Status string }
	f.c.Do("GET", f.c.B("/sales/orders/"+ord.ID), nil, &o)
	if o.Status != "invoiced" {
		t.Fatalf("order status %s", o.Status)
	}
	if st, _ := f.c.Raw("POST", f.c.B("/sales/orders/"+ord.ID+"/delivery"), map[string]any{"date": "2026-12-05"}); st != 409 {
		t.Fatalf("nothing left to deliver: %d", st)
	}
	f.trialBalanceZero()
}

func TestPaymentsWithholdingOverpaymentAndVoid(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000000")}})
	var p struct {
		ID          string
		Amount      money.D `json:"amount"`
		Withholding money.D `json:"withholding"`
		Overpayment money.D `json:"overpayment"`
	}
	// Customer withholds PPh 23 (2% of DPP) and the bank charges 6.500.
	f.c.Do("POST", f.c.B("/sales/payments"), map[string]any{"contact_id": f.customer, "date": "2026-12-10", "bank_charges": "6500",
		"lines": []map[string]any{{"invoice_id": inv.ID, "amount": "1110000",
			"withholdings": []map[string]any{{"kind": "PPH23", "rate": "2", "slip_number": "BP-001", "slip_date": "2026-12-10"}}}}}, &p)
	p1 := p.ID
	eq(t, "withholding", p.Withholding, "20000")
	eq(t, "cash", p.Amount, "1083500")
	eq(t, "AR cleared", f.balance("1-1200"), "0")
	eq(t, "PPh23 prepaid", f.balance("1-1501"), "20000")
	eq(t, "bank charges", f.balance("8-1000"), "6500")
	var got invoice
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if got.Status != "paid" {
		t.Fatalf("status %s", got.Status)
	}
	var n int
	_ = f.c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sales_withholdings WHERE business_id = $1 AND slip_number = 'BP-001'`, f.c.BusinessID).Scan(&n)
	if n != 1 {
		t.Fatalf("withholding rows %d", n)
	}
	// Void blocked with payments.
	if st, body := f.c.Raw("POST", f.c.B("/sales/invoices/"+inv.ID+"/void"), nil); st != 409 || !strings.Contains(string(body), "has_payments") {
		t.Fatalf("void with payment: %d %s", st, body)
	}

	// Overpayment becomes a deposit (customer credit).
	inv2 := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000000")}})
	f.c.Do("POST", f.c.B("/sales/payments"), map[string]any{"contact_id": f.customer, "date": "2026-12-11", "amount": "1200000",
		"lines": []map[string]any{{"invoice_id": inv2.ID, "amount": "1110000"}}}, &p)
	eq(t, "overpayment", p.Overpayment, "90000")
	eq(t, "sales deposit", f.balance("2-1200"), "-90000")
	// Apply the credit to a third invoice.
	inv3 := f.invoice(map[string]any{"lines": []any{f.line("", "1", "100000")}})
	var deps []struct {
		ID      string
		Balance money.D `json:"balance"`
	}
	f.c.Do("GET", f.c.B("/sales/deposits?contact_id="+f.customer), nil, &deps)
	if len(deps) != 1 {
		t.Fatalf("deposits %+v", deps)
	}
	f.c.Do("POST", f.c.B("/sales/deposits/"+deps[0].ID+"/apply"), map[string]any{"invoice_id": inv3.ID, "date": "2026-12-12"}, nil)
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv3.ID), nil, &got)
	eq(t, "inv3 balance", got.Balance, "21000") // 111.000 − 90.000
	eq(t, "deposit used", f.balance("2-1200"), "0")

	// The overpaying payment can't be voided while its credit is used.
	if st, _ := f.c.Raw("POST", f.c.B("/sales/payments/"+p.ID+"/void"), nil); st != 409 {
		t.Fatalf("void with applied credit: %d", st)
	}
	// Void the first payment: invoice open again, withholding reversed.
	f.c.Do("POST", f.c.B("/sales/payments/"+p1+"/void"), nil, nil)
	if st, _ := f.c.Raw("POST", f.c.B("/sales/payments/"+p1+"/void"), nil); st < 400 {
		t.Fatal("double void accepted")
	}
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if got.Status != "unpaid" {
		t.Fatalf("status after void %s", got.Status)
	}
	eq(t, "PPh23 prepaid after void", f.balance("1-1501"), "0")
	f.c.Do("POST", f.c.B("/sales/invoices/"+inv.ID+"/void"), nil, nil)
	f.trialBalanceZero()
}

func TestLockDateRefused(t *testing.T) {
	f := setup(t)
	f.c.Do("PUT", f.c.B("/lock-date"), map[string]any{"lock_date": "2026-11-30"}, nil)
	if st, _ := f.c.Raw("POST", f.c.B("/sales/invoices"), map[string]any{"contact_id": f.customer, "date": "2026-11-15",
		"lines": []any{f.line("", "1", "1000")}}); st < 400 || st >= 500 {
		t.Fatalf("locked date accepted: %d", st)
	}
	inv := f.invoice(map[string]any{"date": "2026-12-01", "lines": []any{f.line("", "1", "1000")}})
	if st, _ := f.c.Raw("PUT", f.c.B("/sales/invoices/"+inv.ID), map[string]any{"contact_id": f.customer, "date": "2026-11-20",
		"lines": []any{f.line("", "1", "1000")}}); st < 400 || st >= 500 {
		t.Fatalf("move into locked period accepted: %d", st)
	}
}

func TestPublicInvoiceClaimAndAccept(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000000")}})
	token := inv.PublicURL[strings.LastIndex(inv.PublicURL, "/")+1:]
	if len(token) < 40 {
		t.Fatalf("token too short: %q", token)
	}
	pub := func(method, path string, body any) (int, []byte) {
		var rd *strings.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = strings.NewReader(string(b))
		} else {
			rd = strings.NewReader("")
		}
		req, _ := http.NewRequest(method, f.c.URL()+"/api/v1/public"+path, rd)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data
	}
	// The invoice number never opens the page.
	if st, _ := pub("GET", "/invoices/"+strings.ReplaceAll(inv.Number, "/", "-"), nil); st != 404 {
		t.Fatalf("number lookup: %d", st)
	}
	st, body := pub("GET", "/invoices/"+token, nil)
	if st != 200 {
		t.Fatalf("public view: %d %s", st, body)
	}
	var view struct {
		Business struct{ Name string }
		Invoice  struct {
			Number string
			Total  money.D
		}
		Payment struct {
			BankAccounts []any `json:"bank_accounts"`
		}
		PoweredBy bool `json:"powered_by"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatal(err)
	}
	if view.Invoice.Number != inv.Number || !view.PoweredBy {
		t.Fatalf("view: %+v", view)
	}
	var viewed int
	_ = f.c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sales_invoices WHERE id = $1 AND first_viewed_at IS NOT NULL`, inv.ID).Scan(&viewed)
	if viewed != 1 {
		t.Fatal("first view not tracked")
	}
	// Claim: no journal, status awaiting_bank.
	if st, body := pub("POST", "/invoices/"+token+"/claim-paid", map[string]any{"payer_name": "Budi", "amount": "1110000", "date": "2026-12-05"}); st != 201 {
		t.Fatalf("claim: %d %s", st, body)
	}
	var got invoice
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if got.Status != "awaiting_bank" {
		t.Fatalf("status %s", got.Status)
	}
	eq(t, "AR after claim", f.balance("1-1200"), "1110000")
	var claims []struct{ ID, Status string }
	f.c.Do("GET", f.c.B("/sales/payment-claims?status=pending"), nil, &claims)
	if len(claims) != 1 {
		t.Fatalf("claims %+v", claims)
	}
	// Accept records the payment (and queues a receipt email).
	var pay struct {
		ID     string
		Amount money.D `json:"amount"`
	}
	f.c.Do("POST", f.c.B("/sales/payment-claims/"+claims[0].ID+"/accept"), map[string]any{}, &pay)
	eq(t, "payment", pay.Amount, "1110000")
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if got.Status != "paid" {
		t.Fatalf("status after accept %s", got.Status)
	}
	var receipts int
	_ = f.c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM email_log WHERE business_id = $1 AND kind = 'receipt'`, f.c.BusinessID).Scan(&receipts)
	if receipts != 1 {
		t.Fatalf("receipts %d", receipts)
	}
	// Paid: the link stops working.
	if st, _ := pub("GET", "/invoices/"+token, nil); st != 410 {
		t.Fatalf("paid link: %d", st)
	}
	if st, _ := f.c.Raw("POST", f.c.B("/sales/payment-claims/"+claims[0].ID+"/accept"), map[string]any{}); st != 409 {
		t.Fatalf("accept twice: %d", st)
	}
	f.trialBalanceZero()
}

func TestSendInvoiceRespectsCap(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000")}})
	sent := 0
	for i := 0; i < 40; i++ {
		st, body := f.c.Raw("POST", f.c.B("/sales/invoices/"+inv.ID+"/send"), map[string]any{"message": "Terima kasih"})
		if st == 402 {
			if !strings.Contains(string(body), "email_limit_reached") {
				t.Fatalf("cap body %s", body)
			}
			break
		}
		if st != 200 {
			t.Fatalf("send: %d %s", st, body)
		}
		sent++
	}
	if sent == 0 || sent >= 40 {
		t.Fatalf("sent %d before the cap", sent)
	}
	var logged int
	_ = f.c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM email_log WHERE business_id = $1 AND kind = 'invoice'`, f.c.BusinessID).Scan(&logged)
	if logged != sent {
		t.Fatalf("logged %d sent %d", logged, sent)
	}
	// Attaching a PDF needs storage.
	if st, _ := f.c.Raw("POST", f.c.B("/sales/invoices/"+inv.ID+"/send"), map[string]any{"attach_pdf": true}); st != 503 {
		t.Fatalf("attach without storage: %d", st)
	}
}

func TestInvoiceListsItsEmails(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000")}})
	other := f.invoice(map[string]any{"lines": []any{f.line("", "1", "1000")}})
	get := func(id string) (emails []sales.InvoiceEmail) {
		var got struct{ Emails []sales.InvoiceEmail }
		f.c.Do("GET", f.c.B("/sales/invoices/"+id), nil, &got)
		return got.Emails
	}
	if n := len(get(inv.ID)); n != 0 {
		t.Fatalf("new invoice has %d emails", n)
	}
	f.c.Do("POST", f.c.B("/sales/invoices/"+inv.ID+"/send"), map[string]any{"to": []string{"a@example.test"}}, nil)
	f.c.Do("POST", f.c.B("/sales/invoices/"+inv.ID+"/remind"), map[string]any{"to": []string{"b@example.test"}}, nil)
	got := get(inv.ID)
	if len(got) != 2 || got[0].Kind != "invoice" || got[0].To[0] != "a@example.test" || got[0].Status != "queued" || got[1].Kind != "reminder" || got[1].Automatic {
		t.Fatalf("emails %+v", got)
	}
	if _, err := f.c.Deps.Pool.Exec(context.Background(), `UPDATE email_log SET status = 'failed', error = 'rejected' WHERE id = $1`, got[0].ID); err != nil {
		t.Fatal(err)
	}
	if got = get(inv.ID); got[0].Status != "failed" || got[0].Error != "rejected" {
		t.Fatalf("failed email %+v", got[0])
	}
	if n := len(get(other.ID)); n != 0 {
		t.Fatalf("other invoice shows %d emails", n)
	}
}

func TestAgeingReportsAndStatement(t *testing.T) {
	f := setup(t)
	// Due dates relative to 2026-12-31: current, 15, 45, 75 and 120 days late.
	for _, due := range []string{"2027-01-10", "2026-12-16", "2026-11-16", "2026-10-17", "2026-09-02"} {
		f.invoice(map[string]any{"date": "2026-09-01", "due_date": due, "lines": []any{map[string]any{"description": "Jasa", "qty": "1", "unit_price": "100000", "tax_ids": []string{}}}})
	}
	var rep struct {
		Rows   []struct{ Values []any }
		Totals []struct{ Values []any }
	}
	f.c.Do("GET", f.c.B("/sales/reports/ar-ageing?as_of=2026-12-31&format=json"), nil, &rep)
	if len(rep.Rows) != 1 || len(rep.Totals) != 1 {
		t.Fatalf("ageing: %+v", rep)
	}
	for i := 1; i <= 5; i++ {
		if v, _ := money.Parse(fmt.Sprint(rep.Totals[0].Values[i])); !v.Equal(money.MustParse("100000")) {
			t.Fatalf("bucket %d: %v", i, rep.Totals[0].Values)
		}
	}
	for _, p := range []string{"/sales/reports/ar-ageing-detail", "/sales/reports/by-customer", "/sales/reports/by-item", "/sales/reports/invoices", "/sales/reports/payments"} {
		for _, format := range []string{"json", "pdf", "xlsx", "csv"} {
			if st, body := f.c.Raw("GET", f.c.B(p+"?from=2026-09-01&to=2026-12-31&format="+format), nil); st != 200 {
				t.Fatalf("%s %s: %d %s", p, format, st, body)
			}
		}
	}
	var stmt struct {
		Totals []struct{ Values []any }
	}
	f.c.Do("GET", f.c.B("/contacts/"+f.customer+"/statement?from=2026-09-01&to=2026-12-31&format=json"), nil, &stmt)
	if v, _ := money.Parse(fmt.Sprint(stmt.Totals[0].Values[5])); !v.Equal(money.MustParse("500000")) {
		t.Fatalf("statement closing: %v", stmt.Totals[0].Values)
	}
	if st, _ := f.c.Raw("GET", f.c.B("/contacts/"+f.customer+"/statement?from=2026-09-01&to=2026-12-31&format=pdf"), nil); st != 200 {
		t.Fatal("statement pdf")
	}
}

func TestQuoteFlowDraftAndListFilters(t *testing.T) {
	f := setup(t)
	var q struct {
		ID    string
		Lines []struct{ ID string }
	}
	f.c.Do("POST", f.c.B("/sales/quotes"), map[string]any{"contact_id": f.customer, "date": "2026-12-01", "expiry_date": "2026-12-31",
		"lines": []any{f.line(f.jasa, "2", "250000")}}, &q)
	var ord struct{ ID string }
	f.c.Do("POST", f.c.B("/sales/quotes/"+q.ID+"/order"), map[string]any{"date": "2026-12-02"}, &ord)
	var draft invoice
	f.c.Do("POST", f.c.B("/sales/orders/"+ord.ID+"/invoice"), map[string]any{"date": "2026-12-03", "draft": true}, &draft)
	if draft.State != "draft" {
		t.Fatalf("draft: %+v", draft)
	}
	eq(t, "no journal for draft", f.balance("1-1200"), "0")
	f.c.Do("POST", f.c.B("/sales/invoices/"+draft.ID+"/post"), nil, nil)
	eq(t, "AR after post", f.balance("1-1200"), draft.Total.String())
	for _, kind := range []string{"quotes/" + q.ID, "orders/" + ord.ID} {
		if st, _ := f.c.Raw("GET", f.c.B("/sales/"+kind+"/pdf"), nil); st != 200 {
			t.Fatalf("%s pdf: %d", kind, st)
		}
	}
	var list []struct{ ID string }
	// Converted with no payment terms: due on the invoice date, so overdue.
	f.c.Do("GET", f.c.B("/sales/invoices?status=overdue&q=Maju&contact_id="+f.customer+"&from=2026-12-01&to=2026-12-31"), nil, &list)
	if len(list) != 1 {
		t.Fatalf("list: %+v", list)
	}
	f.c.Do("GET", f.c.B("/sales/invoices?status=paid"), nil, &list)
	if len(list) != 0 {
		t.Fatalf("paid list: %+v", list)
	}
	f.c.Do("GET", f.c.B("/sales/invoices?overdue=true"), nil, &list)
	if len(list) != 1 {
		t.Fatalf("overdue list: %+v", list)
	}
	f.c.Do("GET", f.c.B("/sales/invoices?q=nomatch"), nil, &list)
	if len(list) != 0 {
		t.Fatalf("search: %+v", list)
	}
}
