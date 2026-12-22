package purchases_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type idDoc struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Status string `json:"status"`
}

func TestPurchaseEndpoints(t *testing.T) {
	c := apitest.New(t)
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	acct := map[string]string{}
	for _, a := range accts {
		acct[a.Code] = a.ID
	}
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	tax := map[string]string{}
	for _, x := range taxes {
		tax[x.Code] = x.ID
	}
	var cats []struct{ ID, Name string }
	c.Do("GET", c.B("/asset-categories"), nil, &cats)
	var sup struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Sumber Makmur", "is_supplier": true, "emails": []string{"ap@sumber.test"},
		"purchase_transaction_code": "04", "payment_terms_days": 14}, &sup)
	var item struct{ ID string }
	c.Do("POST", c.B("/items"), map[string]any{"name": "Gula 1kg", "buy_price": "15000", "purchase_tax_id": tax["PPN12"]}, &item)

	// Order, PDF and email.
	var po struct {
		idDoc
		Lines []struct{ ID string }
	}
	c.Do("POST", c.B("/purchase-orders"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-01", "memo": "Kirim pagi",
		"lines": []map[string]any{{"item_id": item.ID, "qty": "100", "unit_price": "15000"}}}, &po)
	if po.Number == "" || po.Status != "open" || len(po.Lines) != 1 {
		t.Fatalf("po: %+v", po)
	}
	c.Do("PUT", c.B("/purchase-orders/"+po.ID), map[string]any{"supplier_id": sup.ID, "date": "2026-12-01",
		"lines": []map[string]any{{"item_id": item.ID, "qty": "120", "unit_price": "15000"}}}, &po)
	status, body := c.Raw("GET", c.B("/purchase-orders/"+po.ID+"/pdf"), nil)
	if status != 200 || !bytes.HasPrefix(body, []byte("%PDF")) {
		t.Fatalf("po pdf: %d", status)
	}
	var sent struct {
		OK bool `json:"ok"`
	}
	c.Do("POST", c.B("/purchase-orders/"+po.ID+"/email"), map[string]any{"message": "Mohon dikirim minggu ini"}, &sent)
	if !sent.OK {
		t.Fatal("po email not sent")
	}

	// Receipt of 100, then a bill for it at a new price.
	var gr struct {
		idDoc
		Total string
		Lines []struct{ ID string }
	}
	c.Do("POST", c.B("/goods-receipts"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-03", "order_id": po.ID,
		"lines": []map[string]any{{"order_line_id": po.Lines[0].ID, "qty": "100"}}}, &gr)
	if gr.Total != "1500000" {
		t.Fatalf("receipt: %+v", gr)
	}
	c.Do("PUT", c.B("/goods-receipts/"+gr.ID), map[string]any{"supplier_id": sup.ID, "date": "2026-12-03", "order_id": po.ID,
		"lines": []map[string]any{{"order_line_id": po.Lines[0].ID, "qty": "100"}}}, &gr)
	var bill struct {
		idDoc
		AmountDue    string `json:"amount_due"`
		Withholdings []struct{ ID string }
	}
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-05", "supplier_invoice_number": "SM-991",
		"tax_invoice_number": "04002600000099999", "tax_invoice_date": "2026-12-05",
		"lines": []map[string]any{
			{"receipt_line_id": gr.Lines[0].ID, "unit_price": "15500"},
			{"account_id": acct["6-1004"], "description": "Ongkos bongkar", "qty": "1", "unit_price": "500000", "tax_ids": []string{tax["PPH23-TEKNIK"]}},
		}}, &bill)
	// 1.550.000 + PPN 170.500 + 500.000 - PPh 10.000
	if bill.AmountDue != "2210500" || len(bill.Withholdings) != 1 {
		t.Fatalf("bill: %+v", bill)
	}
	c.Do("PUT", c.B("/purchase-withholdings/"+bill.Withholdings[0].ID), map[string]any{"slip_number": "BP-77", "slip_date": "2026-12-05"}, nil)
	var ws []struct {
		SlipNumber string `json:"slip_number"`
	}
	c.Do("GET", c.B("/purchase-withholdings?from=2026-12-01&to=2026-12-31"), nil, &ws)
	if len(ws) != 1 || ws[0].SlipNumber != "BP-77" {
		t.Fatalf("withholdings: %+v", ws)
	}
	var list []struct {
		Number  string
		Balance *string
	}
	c.Do("GET", c.B("/purchase-bills?unpaid=1&q=SM-991&from=2026-12-01&to=2026-12-31&supplier_id="+sup.ID), nil, &list)
	if len(list) != 1 || list[0].Balance == nil || *list[0].Balance != "2210500" {
		t.Fatalf("bill list: %+v", list)
	}

	// Invoice exchange.
	var ex struct {
		idDoc
		Total string
	}
	c.Do("POST", c.B("/invoice-exchanges"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-06", "planned_payment_date": "2026-12-20", "bill_ids": []string{bill.ID}}, &ex)
	c.Do("POST", c.B("/invoice-exchanges/"+ex.ID+"/status"), map[string]any{"status": "scheduled"}, &ex)
	if ex.Status != "scheduled" || ex.Total != "2210500" {
		t.Fatalf("exchange: %+v", ex)
	}

	// Down payment applied, then a giro payment for the rest.
	var dep idDoc
	c.Do("POST", c.B("/purchase-deposits"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-02", "account_id": acct["1-1101"], "amount": "210500"}, &dep)
	var app1 struct{ ID string }
	c.Do("POST", c.B("/purchase-deposits/"+dep.ID+"/apply"), map[string]any{"bill_id": bill.ID, "date": "2026-12-06", "amount": "210500"}, &app1)
	var pay struct {
		idDoc
		GiroClearedDate *string `json:"giro_cleared_date"`
	}
	c.Do("POST", c.B("/purchase-payments"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-20", "account_id": acct["1-1101"], "method": "giro",
		"giro_number": "BG-0001", "giro_due_date": "2026-12-27", "amount": "2000000", "allocations": []map[string]any{{"bill_id": bill.ID, "amount": "2000000"}}}, &pay)
	c.Do("POST", c.B("/purchase-payments/"+pay.ID+"/clear-giro"), map[string]any{"date": "2026-12-27"}, &pay)
	if pay.GiroClearedDate == nil {
		t.Fatalf("giro not cleared: %+v", pay)
	}
	status, body = c.Raw("GET", c.B("/purchase-payments/"+pay.ID+"/pdf?lang=en"), nil)
	if status != 200 || !bytes.HasPrefix(body, []byte("%PDF")) {
		t.Fatalf("voucher pdf: %d", status)
	}
	var paid struct{ Status, Balance string }
	c.Do("GET", c.B("/purchase-bills/"+bill.ID), nil, &paid)
	if paid.Status != "paid" || paid.Balance != "0" {
		t.Fatalf("bill after payment: %+v", paid)
	}
	var exAfter struct {
		AllPaid bool `json:"all_paid"`
	}
	c.Do("GET", c.B("/invoice-exchanges/"+ex.ID), nil, &exAfter)
	if !exAfter.AllPaid {
		t.Fatal("exchange should show all bills paid")
	}

	// A return of 10 creates a supplier credit (the bill is paid).
	var full struct {
		Lines []struct{ ID string }
	}
	c.Do("GET", c.B("/purchase-bills/"+bill.ID), nil, &full)
	var ret struct {
		idDoc
		DepositID *string `json:"deposit_id"`
	}
	c.Do("POST", c.B("/purchase-returns"), map[string]any{"bill_id": bill.ID, "date": "2026-12-28", "lines": []map[string]any{{"bill_line_id": full.Lines[0].ID, "qty": "10"}}}, &ret)
	if ret.DepositID == nil {
		t.Fatalf("return: %+v", ret)
	}
	c.Do("POST", c.B("/purchase-returns/"+ret.ID+"/void"), map[string]any{}, nil)

	// An asset bill, voided.
	var assetBill idDoc
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-10",
		"lines": []map[string]any{{"asset_category_id": cats[0].ID, "asset_name": "Rak gudang", "qty": "1", "unit_price": "2500000"}}}, &assetBill)
	c.Do("POST", c.B("/purchase-bills/"+assetBill.ID+"/void"), map[string]any{}, nil)

	// Reports in JSON and files.
	for _, p := range []string{"/purchase-reports/ap-ageing?as_of=2026-12-31", "/purchase-reports/ap-ageing?detail=1&as_of=2026-12-31",
		"/purchase-reports/purchases-by-supplier?from=2026-12-01&to=2026-12-31", "/purchase-reports/purchases-by-item?from=2026-12-01&to=2026-12-31",
		"/purchase-reports/outstanding-orders", "/purchase-reports/grni?as_of=2026-12-31", "/purchase-reports/pph-withheld?from=2026-12-01&to=2026-12-31",
		"/suppliers/" + sup.ID + "/statement?from=2026-12-01&to=2026-12-31"} {
		var rep struct {
			Kind string
			Rows []json.RawMessage
		}
		c.Do("GET", c.B(p), nil, &rep)
		if rep.Kind == "" {
			t.Fatalf("%s: no report", p)
		}
		for _, f := range []string{"xlsx", "pdf", "csv"} {
			sep := "&"
			if !bytes.Contains([]byte(p), []byte("?")) {
				sep = "?"
			}
			if st, _ := c.Raw("GET", c.B(p+sep+"format="+f), nil); st != 200 {
				t.Fatalf("%s as %s: %d", p, f, st)
			}
		}
	}
	var stmt struct {
		Totals []struct {
			Values []any `json:"values"`
		}
	}
	c.Do("GET", c.B("/suppliers/"+sup.ID+"/statement?from=2026-12-01&to=2026-12-31"), nil, &stmt)
	if len(stmt.Totals) != 1 || stmt.Totals[0].Values[5] != "0.00" {
		t.Fatalf("statement closing: %+v", stmt.Totals)
	}

	// Lists of every document.
	for _, p := range []string{"/purchase-orders", "/goods-receipts", "/purchase-payments", "/purchase-deposits", "/purchase-returns", "/invoice-exchanges"} {
		var rows []idDoc
		c.Do("GET", c.B(p+"?from=2026-12-01&to=2026-12-31"), nil, &rows)
		if len(rows) == 0 {
			t.Fatalf("%s: empty list", p)
		}
		c.Do("GET", c.B(p+"/"+rows[0].ID), nil, nil)
	}

	// Errors: unknown supplier, closing and voiding.
	if st, _ := c.Raw("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": "00000000-0000-0000-0000-000000000000", "date": "2026-12-01",
		"lines": []map[string]any{{"account_id": acct["6-1001"], "qty": "1", "unit_price": "1"}}}); st != 422 {
		t.Fatalf("unknown supplier: %d", st)
	}
	if st, _ := c.Raw("POST", c.B("/purchase-bills/"+bill.ID+"/void"), map[string]any{}); st != 409 {
		t.Fatalf("void paid bill: %d", st)
	}
	c.Do("POST", c.B("/purchase-payments/"+pay.ID+"/unclear-giro"), map[string]any{}, nil)
	c.Do("POST", c.B("/purchase-payments/"+pay.ID+"/void"), map[string]any{}, nil)
	c.Do("DELETE", c.B("/purchase-deposit-applications/"+app1.ID), nil, nil)
	c.Do("POST", c.B("/purchase-deposits/"+dep.ID+"/void"), map[string]any{}, nil)
	c.Do("POST", c.B("/purchase-orders/"+po.ID+"/close"), map[string]any{}, nil)
	c.Do("POST", c.B("/purchase-orders/"+po.ID+"/reopen"), map[string]any{}, nil)
	if st, _ := c.Raw("POST", c.B("/purchase-orders/"+po.ID+"/void"), map[string]any{}); st != 409 {
		t.Fatalf("void used order: %d", st)
	}
	c.Do("DELETE", c.B("/invoice-exchanges/"+ex.ID), nil, nil)
	c.Do("POST", c.B("/purchase-bills/"+bill.ID+"/void"), map[string]any{}, nil)
	c.Do("POST", c.B("/goods-receipts/"+gr.ID+"/void"), map[string]any{}, nil)
	c.Do("POST", c.B("/purchase-orders/"+po.ID+"/void"), map[string]any{}, nil)
}

func TestPurchaseMCPTools(t *testing.T) {
	e := setup(t)
	tools := map[string]app.MCPTool{}
	for _, tl := range app.MCPTools() {
		tools[tl.Name] = tl
	}
	for _, n := range []string{"list_bills", "get_bill", "ap_ageing", "create_bill", "record_bill_payment"} {
		if _, ok := tools[n]; !ok {
			t.Fatalf("tool %s not registered", n)
		}
	}
	if !tools["create_bill"].Write || !tools["record_bill_payment"].Write || tools["list_bills"].Write {
		t.Fatal("write flags wrong")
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
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	bill := call("create_bill", map[string]any{"supplier_id": e.sup.String(), "date": "2026-12-01", "supplier_invoice_number": "X-1",
		"lines": []map[string]any{{"account_code": "6-1003", "description": "Langganan software", "unit_price": "1000000", "tax_codes": []string{"PPN12", "PPH23-SOFTWARE"}}}})
	if bill["amount_due"] != "1090000" {
		t.Fatalf("create_bill: %v", bill["amount_due"])
	}
	got := call("get_bill", map[string]any{"number": bill["number"]})
	if got["id"] != bill["id"] {
		t.Fatalf("get_bill: %v", got["id"])
	}
	if l := call("list_bills", map[string]any{"unpaid": true}); l["count"] != float64(1) {
		t.Fatalf("list_bills: %v", l)
	}
	if a := call("ap_ageing", map[string]any{"as_of": "2026-12-31"}); a["total"] != "1090000" {
		t.Fatalf("ap_ageing: %v", a["total"])
	}
	p := call("record_bill_payment", map[string]any{"bill_number": bill["number"], "date": "2026-12-10", "account_code": "1-1101"})
	if p["amount"] != "1090000" {
		t.Fatalf("payment: %v", p)
	}
	e.eq("ap", e.bal("2-1000"), "0")
	// PPh withheld when paying: the default amount is the balance less PPh.
	bill = call("create_bill", map[string]any{"supplier_id": e.sup.String(), "date": "2026-12-01",
		"lines": []map[string]any{{"account_code": "6-1003", "unit_price": "1000000", "tax_codes": []string{"PPN12"}}}})
	p = call("record_bill_payment", map[string]any{"bill_number": bill["number"], "date": "2026-12-10", "account_code": "1-1101", "pph_tax_code": "PPH23-SOFTWARE"})
	if p["amount"] != "1090000" || p["withheld"] != "20000" {
		t.Fatalf("payment with PPh: %v", p)
	}
	e.eq("ap after PPh payment", e.bal("2-1000"), "0")
}
