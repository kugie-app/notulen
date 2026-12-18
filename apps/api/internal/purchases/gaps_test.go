package purchases_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func eqD(t *testing.T, what string, got money.D, want string) {
	t.Helper()
	if !got.Equal(money.MustParse(want)) {
		t.Fatalf("%s = %s, want %s", what, got, want)
	}
}

func TestBillSettlementsListTaxAndReceiptUnits(t *testing.T) {
	c := apitest.New(t)
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	acct := map[string]string{}
	for _, a := range accts {
		acct[a.Code] = a.ID
	}
	var units []struct{ ID, Code string }
	c.Do("GET", c.B("/units"), nil, &units)
	unit := map[string]string{}
	for _, u := range units {
		unit[u.Code] = u.ID
	}
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	ppn := ""
	for _, x := range taxes {
		if x.Code == "PPN12" {
			ppn = x.ID
		}
	}
	var sup struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Teh Wangi", "is_supplier": true, "purchase_transaction_code": "04"}, &sup)
	var item struct{ ID string }
	c.Do("POST", c.B("/items"), map[string]any{"name": "Teh Celup", "unit_id": unit["PCS"], "purchase_tax_id": ppn,
		"units": []map[string]any{{"unit_id": unit["BOX"], "factor": "24"}}}, &item)

	// 5 boxes received, 2 billed.
	var gr struct {
		ID    string
		Lines []struct{ ID string }
	}
	c.Do("POST", c.B("/goods-receipts"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-01",
		"lines": []map[string]any{{"item_id": item.ID, "qty": "5", "unit_id": unit["BOX"], "unit_cost": "240000"}}}, &gr)
	var bill struct {
		ID, Number string
		Lines      []struct{ ID string }
	}
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-02",
		"lines": []map[string]any{{"receipt_line_id": gr.Lines[0].ID, "qty": "2", "unit_price": "250000", "tax_ids": []string{ppn}}}}, &bill)
	var rcp struct {
		Lines []struct {
			Qty             money.D `json:"qty"`
			QtyBilled       money.D `json:"qty_billed"`
			BaseQtyBilled   money.D `json:"base_qty_billed"`
			QtyUnbilled     money.D `json:"qty_unbilled"`
			BaseQtyUnbilled money.D `json:"base_qty_unbilled"`
		}
	}
	c.Do("GET", c.B("/goods-receipts/"+gr.ID), nil, &rcp)
	l := rcp.Lines[0]
	eqD(t, "qty billed (boxes)", l.QtyBilled, "2")
	eqD(t, "base qty billed (pcs)", l.BaseQtyBilled, "48")
	eqD(t, "qty unbilled", l.QtyUnbilled, "3")
	eqD(t, "base qty unbilled", l.BaseQtyUnbilled, "72")

	// Bill: DPP 500.000, PPN 55.000, total 555.000. Settle with a deposit,
	// a payment (with discount) and a return.
	var dep struct{ ID, Number string }
	c.Do("POST", c.B("/purchase-deposits"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-01", "account_id": acct["1-1101"], "amount": "100000"}, &dep)
	c.Do("POST", c.B("/purchase-deposits/"+dep.ID+"/apply"), map[string]any{"bill_id": bill.ID, "date": "2026-12-03", "amount": "100000"}, nil)
	var pay struct{ ID string }
	c.Do("POST", c.B("/purchase-payments"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-04", "account_id": acct["1-1101"],
		"amount": "190000", "allocations": []map[string]any{{"bill_id": bill.ID, "amount": "190000", "discount": "10000"}}}, &pay)
	var ret struct{ ID string }
	c.Do("POST", c.B("/purchase-returns"), map[string]any{"bill_id": bill.ID, "date": "2026-12-05",
		"lines": []map[string]any{{"bill_line_id": bill.Lines[0].ID, "qty": "1"}}}, &ret)

	var got struct {
		Balance     money.D `json:"balance"`
		Settlements []struct {
			Type          string
			ID            string
			ApplicationID *string `json:"application_id"`
			Number        string
			Date          string
			Amount        money.D
			Discount      money.D
			State         string
		}
	}
	c.Do("GET", c.B("/purchase-bills/"+bill.ID), nil, &got)
	s := got.Settlements
	if len(s) != 3 || s[0].Type != "deposit" || s[0].ID != dep.ID || s[0].ApplicationID == nil || s[1].Type != "payment" || s[1].ID != pay.ID || s[2].Type != "return" || s[2].ID != ret.ID {
		t.Fatalf("settlements %+v", s)
	}
	eqD(t, "deposit", s[0].Amount, "100000")
	eqD(t, "payment incl. discount", s[1].Amount, "200000")
	eqD(t, "payment discount", s[1].Discount, "10000")
	eqD(t, "return", s[2].Amount, "255000") // half the bill: 250.000 + PPN 27.500 capped at the balance 255.000
	eqD(t, "balance", got.Balance, "0")

	c.Do("POST", c.B("/purchase-returns/"+ret.ID+"/void"), nil, nil)
	c.Do("GET", c.B("/purchase-bills/"+bill.ID), nil, &got)
	if got.Settlements[2].State != "void" {
		t.Fatalf("void return %+v", got.Settlements[2])
	}

	var rows []struct {
		ID            string
		DPP           *money.D `json:"dpp"`
		PPN           *money.D `json:"ppn"`
		PPNCreditable *bool    `json:"ppn_creditable"`
	}
	c.Do("GET", c.B("/purchase-bills?supplier_id="+sup.ID), nil, &rows)
	if len(rows) != 1 || rows[0].PPN == nil || rows[0].DPP == nil || rows[0].PPNCreditable == nil || !*rows[0].PPNCreditable {
		t.Fatalf("bill rows %+v", rows)
	}
	eqD(t, "row dpp", *rows[0].DPP, "500000")
	eqD(t, "row ppn", *rows[0].PPN, "55000")
}
