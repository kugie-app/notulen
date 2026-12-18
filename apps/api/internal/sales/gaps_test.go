package sales_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/money"
)

type progressRow struct {
	LineID    string  `json:"line_id"`
	Qty       money.D `json:"qty"`
	Used      money.D `json:"used"`
	Remaining money.D `json:"remaining"`
}

func TestQuoteToInvoiceKeepsRemaining(t *testing.T) {
	f := setup(t)
	var qt struct {
		ID       string
		Status   string
		Lines    []struct{ ID string }
		Progress []progressRow
	}
	f.c.Do("POST", f.c.B("/sales/quotes"), map[string]any{"contact_id": f.customer, "date": "2026-12-01",
		"lines": []any{f.line(f.kopi, "10", "45000"), f.line(f.jasa, "1", "200000")}}, &qt)
	if len(qt.Progress) != 2 {
		t.Fatalf("progress %+v", qt.Progress)
	}
	eq(t, "quote remaining before", qt.Progress[0].Remaining, "10")
	kopi := qt.Lines[0].ID

	// Part of the quote straight to an invoice.
	var inv struct {
		invoice
		OrderID *string `json:"order_id"`
	}
	f.c.Do("POST", f.c.B("/sales/quotes/"+qt.ID+"/invoice"), map[string]any{"date": "2026-12-02",
		"lines": []map[string]any{{"source_line_id": kopi, "qty": "4"}}}, &inv)
	eq(t, "invoice dpp", inv.DPP, "180000")
	if inv.State != "posted" || inv.OrderID == nil {
		t.Fatalf("invoice %+v", inv)
	}
	eq(t, "COGS issued by invoice", f.balance("5-1000"), "120000")
	f.c.Do("GET", f.c.B("/sales/quotes/"+qt.ID), nil, &qt)
	if qt.Status != "partially_ordered" {
		t.Fatalf("quote status %s", qt.Status)
	}
	eq(t, "kopi used", qt.Progress[0].Used, "4")
	eq(t, "kopi remaining", qt.Progress[0].Remaining, "6")
	eq(t, "jasa remaining", qt.Progress[1].Remaining, "1")
	var o struct{ Status string }
	f.c.Do("GET", f.c.B("/sales/orders/"+*inv.OrderID), nil, &o)
	if o.Status != "invoiced" {
		t.Fatalf("order status %s", o.Status)
	}

	// Over-asking is refused and leaves nothing behind (one transaction).
	if st, _ := f.c.Raw("POST", f.c.B("/sales/quotes/"+qt.ID+"/invoice"), map[string]any{"date": "2026-12-02",
		"lines": []map[string]any{{"source_line_id": kopi, "qty": "7"}}}); st != 422 {
		t.Fatalf("over-invoice: %d", st)
	}
	// The rest as a draft.
	f.c.Do("POST", f.c.B("/sales/quotes/"+qt.ID+"/invoice"), map[string]any{"date": "2026-12-03", "draft": true}, &inv)
	if inv.State != "draft" {
		t.Fatalf("draft state %s", inv.State)
	}
	eq(t, "rest dpp", inv.DPP, "470000")
	f.c.Do("GET", f.c.B("/sales/quotes/"+qt.ID), nil, &qt)
	if qt.Status != "ordered" {
		t.Fatalf("quote status %s", qt.Status)
	}
	if st, body := f.c.Raw("POST", f.c.B("/sales/quotes/"+qt.ID+"/invoice"), nil); st != 409 || !strings.Contains(string(body), "nothing_remaining") {
		t.Fatalf("nothing left: %d %s", st, body)
	}
	f.trialBalanceZero()
}

func TestDeliveryProgress(t *testing.T) {
	f := setup(t)
	var ord struct {
		ID    string
		Lines []struct{ ID string }
	}
	f.c.Do("POST", f.c.B("/sales/orders"), map[string]any{"contact_id": f.customer, "date": "2026-12-01",
		"lines": []any{f.line(f.kopi, "10", "45000")}}, &ord)
	var del struct {
		ID       string
		Lines    []struct{ ID string }
		Progress []progressRow
	}
	f.c.Do("POST", f.c.B("/sales/orders/"+ord.ID+"/delivery"), map[string]any{"date": "2026-12-02",
		"lines": []map[string]any{{"source_line_id": ord.Lines[0].ID, "qty": "4"}}}, &del)
	eq(t, "delivery remaining before", del.Progress[0].Remaining, "4")
	f.c.Do("POST", f.c.B("/sales/deliveries/"+del.ID+"/invoice"), map[string]any{"date": "2026-12-03",
		"lines": []map[string]any{{"source_line_id": del.Lines[0].ID, "qty": "3"}}}, nil)
	f.c.Do("GET", f.c.B("/sales/deliveries/"+del.ID), nil, &del)
	if del.Progress[0].LineID != del.Lines[0].ID {
		t.Fatalf("progress line %+v", del.Progress)
	}
	eq(t, "delivery invoiced", del.Progress[0].Used, "3")
	eq(t, "delivery remaining", del.Progress[0].Remaining, "1")
}

func TestInvoiceSettlementsListAndPublicLines(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"lines": []any{f.line(f.kopi, "10", "100000")}}) // DPP 1.000.000, total 1.110.000
	// Payment with PPh 23 withheld on half the DPP.
	var pay struct{ ID string }
	f.c.Do("POST", f.c.B("/sales/payments"), map[string]any{"contact_id": f.customer, "date": "2026-12-05",
		"lines": []map[string]any{{"invoice_id": inv.ID, "amount": "500000",
			"withholdings": []map[string]any{{"kind": "PPH23", "rate": "2", "base": "500000"}}}}}, &pay)
	// A down payment applied.
	var dep struct{ ID, Number string }
	f.c.Do("POST", f.c.B("/sales/deposits"), map[string]any{"contact_id": f.customer, "date": "2026-12-04", "amount": "100000", "notes": "DP proyek kopi"}, &dep)
	f.c.Do("POST", f.c.B("/sales/deposits/"+dep.ID+"/apply"), map[string]any{"invoice_id": inv.ID, "date": "2026-12-06", "amount": "100000"}, nil)
	// A return of one bag.
	var full invoice
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &full)
	var ret struct{ ID string }
	f.c.Do("POST", f.c.B("/sales/returns"), map[string]any{"invoice_id": inv.ID, "date": "2026-12-07", "reason": "Rusak",
		"items": []map[string]any{{"invoice_line_id": full.Lines[0].ID, "qty": "1"}}}, &ret)

	var got struct {
		Balance     money.D `json:"balance"`
		Settlements []struct {
			Type            string
			ID              string
			ApplicationID   *string `json:"application_id"`
			Number          string
			Date            string
			Amount          money.D
			Withholding     money.D
			WithholdingBase money.D `json:"withholding_base"`
			State           string
		}
	}
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if len(got.Settlements) != 3 {
		t.Fatalf("settlements %+v", got.Settlements)
	}
	s := got.Settlements
	if s[0].Type != "payment" || s[0].ID != pay.ID || s[0].Date != "2026-12-05" || s[0].State != "posted" {
		t.Fatalf("payment settlement %+v", s[0])
	}
	eq(t, "payment amount", s[0].Amount, "500000")
	eq(t, "payment withholding", s[0].Withholding, "10000")
	eq(t, "payment withholding base", s[0].WithholdingBase, "500000")
	if s[1].Type != "deposit" || s[1].ID != dep.ID || s[1].Number != dep.Number || s[1].ApplicationID == nil {
		t.Fatalf("deposit settlement %+v", s[1])
	}
	eq(t, "deposit amount", s[1].Amount, "100000")
	if s[2].Type != "return" || s[2].ID != ret.ID {
		t.Fatalf("return settlement %+v", s[2])
	}
	eq(t, "return amount", s[2].Amount, "111000")
	eq(t, "balance", got.Balance, "399000")

	// A voided payment stays in the list, flagged.
	f.c.Do("POST", f.c.B("/sales/payments/"+pay.ID+"/void"), nil, nil)
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if got.Settlements[0].State != "void" {
		t.Fatalf("void payment %+v", got.Settlements[0])
	}

	// List rows carry DPP and PPN.
	var rows []struct {
		ID  string
		DPP money.D `json:"dpp"`
		PPN money.D `json:"ppn"`
	}
	f.c.Do("GET", f.c.B("/sales/invoices?q="+strings.ReplaceAll(inv.Number, "/", "%2F")), nil, &rows)
	if len(rows) != 1 {
		t.Fatalf("rows %+v", rows)
	}
	eq(t, "row dpp", rows[0].DPP, "1000000")
	eq(t, "row ppn", rows[0].PPN, "110000")

	// Deposits search.
	var deps []struct{ ID string }
	f.c.Do("GET", f.c.B("/sales/deposits?q=proyek"), nil, &deps)
	if len(deps) != 1 || deps[0].ID != dep.ID {
		t.Fatalf("deposit search %+v", deps)
	}
	f.c.Do("GET", f.c.B("/sales/deposits?q=Maju"), nil, &deps)
	if len(deps) != 1 {
		t.Fatalf("deposit search by customer %+v", deps)
	}
	f.c.Do("GET", f.c.B("/sales/deposits?q=nothing-like-this"), nil, &deps)
	if len(deps) != 0 {
		t.Fatalf("deposit search miss %+v", deps)
	}
}

func TestInvoiceSettlementsPendingClaimAndPublicLines(t *testing.T) {
	f := setup(t)
	inv := f.invoice(map[string]any{"prices_include_tax": true,
		"lines": []any{map[string]any{"description": "Jasa", "qty": "2", "unit_price": "560000", "tax_ids": []string{f.ppn},
			"discount": map[string]any{"amount": "10000"}}}})
	token := inv.PublicURL[strings.LastIndex(inv.PublicURL, "/")+1:]
	st, body := pubGet(t, f, "/invoices/"+token)
	if st != 200 {
		t.Fatalf("public %d %s", st, body)
	}
	var view struct {
		Invoice struct {
			Lines []struct {
				Subtotal money.D `json:"subtotal"`
				DPP      money.D `json:"dpp"`
				OtherDPP money.D `json:"other_dpp"`
				PPN      money.D `json:"ppn"`
				Total    money.D `json:"total"`
			}
		}
	}
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatal(err)
	}
	l := view.Invoice.Lines[0]
	// 1.100.000 incl. PPN after the line discount: 1.000.000 before tax.
	eq(t, "line subtotal", l.Subtotal, "1000000")
	eq(t, "line dpp", l.DPP, "1000000")
	eq(t, "line other dpp", l.OtherDPP, "916666")
	eq(t, "line ppn", l.PPN, "110000")
	eq(t, "line total", l.Total, "1110000")

	if st, body := pubPost(t, f, "/invoices/"+token+"/claim-paid", map[string]any{"payer_name": "Budi", "amount": "1110000", "date": "2026-12-05"}); st != 201 {
		t.Fatalf("claim %d %s", st, body)
	}
	var got struct {
		Settlements []struct {
			Type, State string
			Amount      money.D
		}
	}
	f.c.Do("GET", f.c.B("/sales/invoices/"+inv.ID), nil, &got)
	if len(got.Settlements) != 1 || got.Settlements[0].Type != "claim" || got.Settlements[0].State != "pending" {
		t.Fatalf("claim settlement %+v", got.Settlements)
	}
	eq(t, "claim amount", got.Settlements[0].Amount, "1110000")
}

func pubDo(t *testing.T, f *fx, method, path string, body any) (int, []byte) {
	t.Helper()
	b, _ := json.Marshal(body)
	if body == nil {
		b = nil
	}
	req, _ := http.NewRequest(method, f.c.URL()+"/api/v1/public"+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func pubGet(t *testing.T, f *fx, path string) (int, []byte) { return pubDo(t, f, "GET", path, nil) }

func pubPost(t *testing.T, f *fx, path string, body any) (int, []byte) {
	return pubDo(t, f, "POST", path, body)
}
