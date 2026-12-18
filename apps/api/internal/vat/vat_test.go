package vat_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/actions"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

type doc struct {
	ID           string  `json:"id"`
	Number       string  `json:"number"`
	DPP          money.D `json:"dpp"`
	PPN          money.D `json:"ppn"`
	Withholdings []struct {
		ID string `json:"id"`
	} `json:"withholdings"`
	Lines []struct {
		ID string `json:"id"`
	} `json:"lines"`
}

type fx struct {
	t                        *testing.T
	c                        *apitest.Client
	tax, acct                map[string]string
	pcs, kopi, jasa          string
	custA, custB, custNoTax  string
	sup, sup2, vendor        string
	inv04, inv01, invNoTax   doc
	ret                      doc
	bill, billNC, billNoNSFP doc
	exp                      doc
}

func eq(t *testing.T, what string, got money.D, want money.D) {
	t.Helper()
	if !got.Equal(want) {
		t.Fatalf("%s = %s, want %s", what, got, want)
	}
}

func setup(t *testing.T) *fx {
	t.Helper()
	c := apitest.New(t)
	f := &fx{t: t, c: c, tax: map[string]string{}, acct: map[string]string{}}
	ctx := context.Background()
	if _, err := c.Deps.Pool.Exec(ctx, `UPDATE businesses SET npwp = '0012345678901234', nitku = '0012345678901234000000', is_pkp = true WHERE id = $1`, c.BusinessID); err != nil {
		t.Fatal(err)
	}
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	for _, x := range taxes {
		f.tax[x.Code] = x.ID
	}
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	for _, a := range accts {
		f.acct[a.Code] = a.ID
	}
	var units []struct{ ID, Code string }
	c.Do("GET", c.B("/units"), nil, &units)
	for _, u := range units {
		if u.Code == "PCS" {
			f.pcs = u.ID
		}
	}
	var it struct{ ID string }
	c.Do("POST", c.B("/items"), map[string]any{"name": "Kopi Bubuk 250g", "unit_id": f.pcs, "sell_price": "45000", "type": "non_inventory", "track_stock": false,
		"coretax_code": "090100", "coretax_kind": "goods"}, &it)
	f.kopi = it.ID
	c.Do("POST", c.B("/items"), map[string]any{"name": "Jasa Instalasi", "type": "service", "coretax_kind": "service"}, &it)
	f.jasa = it.ID
	contact := func(body map[string]any) string {
		var x struct{ ID string }
		c.Do("POST", c.B("/contacts"), body, &x)
		return x.ID
	}
	f.custA = contact(map[string]any{"name": "PT Maju Jaya", "is_customer": true, "tax_id_number": "01.234.567.8-901.000", "emails": []string{"ap@maju.test"}})
	f.custB = contact(map[string]any{"name": "CV Lancar", "is_customer": true, "tax_id_number": "0987654321098765", "sales_transaction_code": "01"})
	f.custNoTax = contact(map[string]any{"name": "Toko Tanpa NPWP", "is_customer": true})
	f.sup = contact(map[string]any{"name": "PT Sumber Makmur", "is_supplier": true, "tax_id_number": "0111222333444555", "purchase_transaction_code": "04"})
	f.sup2 = contact(map[string]any{"name": "PT Kedua", "is_supplier": true, "tax_id_number": "0222333444555666"})
	f.vendor = contact(map[string]any{"name": "Konsultan Pajak", "is_supplier": true, "tax_id_number": "0333444555666777"})
	return f
}

func (f *fx) invoice(contact, date, code string, lines ...map[string]any) doc {
	f.t.Helper()
	var d doc
	due := "2026-11-20"
	if date > due {
		due = date
	}
	body := map[string]any{"contact_id": contact, "date": date, "due_date": due, "lines": lines}
	if code != "" {
		body["transaction_code"] = code
	}
	f.c.Do("POST", f.c.B("/sales/invoices"), body, &d)
	return d
}

func (f *fx) line(item, qty, price string) map[string]any {
	return map[string]any{"item_id": item, "qty": qty, "unit_price": price, "tax_ids": []string{f.tax["PPN12"]}}
}

func (f *fx) bills(withNSFP bool) {
	f.t.Helper()
	c := f.c
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": f.sup, "date": "2026-11-05", "due_date": "2026-11-10",
		"tax_invoice_number": "04002600000099999", "tax_invoice_date": "2026-11-05",
		"lines": []map[string]any{
			{"account_id": f.acct["6-1004"], "description": "Bahan", "qty": "1", "unit_price": "1500000", "tax_ids": []string{f.tax["PPN12"]}},
			{"account_id": f.acct["6-1004"], "description": "Servis mesin", "qty": "1", "unit_price": "500000", "tax_ids": []string{f.tax["PPH23-TEKNIK"]}},
		}}, &f.bill)
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": f.sup2, "date": "2026-11-06", "ppn_creditable": false,
		"lines": []map[string]any{{"account_id": f.acct["6-1004"], "description": "Jamuan", "qty": "1", "unit_price": "1000000", "tax_ids": []string{f.tax["PPN12"]}}}}, &f.billNC)
	if !withNSFP {
		c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": f.sup2, "date": "2026-11-07",
			"lines": []map[string]any{{"account_id": f.acct["6-1004"], "description": "ATK", "qty": "1", "unit_price": "200000", "tax_ids": []string{f.tax["PPN12"]}}}}, &f.billNoNSFP)
	}
	c.Do("POST", c.B("/expenses"), map[string]any{"date": "2026-11-10", "contact_id": f.vendor, "pay_from_account_id": f.acct["1-1101"],
		"lines": []map[string]any{{"account_id": f.acct["6-1007"], "amount": "5000000", "tax_ids": []string{f.tax["PPN12"], f.tax["PPH23-KONSULTAN"]}}}}, &f.exp)
}

type worksheet struct {
	Status string `json:"status"`
	Output struct {
		PPN       money.D `json:"ppn"`
		ReturnPPN money.D `json:"return_ppn"`
		NetPPN    money.D `json:"net_ppn"`
		ByCode    []struct {
			Code  string  `json:"code"`
			Count int     `json:"count"`
			PPN   money.D `json:"ppn"`
		} `json:"by_code"`
	} `json:"output"`
	Input struct {
		NetPPN           money.D `json:"net_ppn"`
		NonCreditablePPN money.D `json:"non_creditable_ppn"`
		ReturnPPN        money.D `json:"return_ppn"`
	} `json:"input"`
	NetPPN  money.D `json:"net_ppn"`
	Result  string  `json:"result"`
	OutDocs []struct {
		Type   string `json:"type"`
		Number string `json:"number"`
	} `json:"output_documents"`
	InDocs []struct {
		Type string `json:"type"`
	} `json:"input_documents"`
	Issues []vat.Issue `json:"issues"`
}

func hasIssue(ws worksheet, number, field, code string) bool {
	for _, i := range ws.Issues {
		if i.Number == number && i.Field == field && i.Code == code {
			return true
		}
	}
	return false
}

func xmllint(t *testing.T, xsd string, data []byte) {
	t.Helper()
	bin, err := exec.LookPath("xmllint")
	if err != nil {
		t.Log("xmllint not installed; skipping XSD check")
		return
	}
	file := filepath.Join(t.TempDir(), "doc.xml")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "--noout", "--schema", filepath.Join("..", "coretax", "testdata", xsd), file).CombinedOutput(); err != nil {
		t.Fatalf("xmllint: %v\n%s\n%s", err, out, data)
	}
}

func TestVATWorksheetExportAndLock(t *testing.T) {
	f := setup(t)
	c := f.c
	f.inv04 = f.invoice(f.custA, "2026-11-03", "", f.line(f.kopi, "10", "45000"))
	f.inv01 = f.invoice(f.custB, "2026-11-04", "01", f.line(f.jasa, "1", "1000000"))
	f.invNoTax = f.invoice(f.custNoTax, "2026-11-04", "", f.line(f.kopi, "1", "45000"))
	// An invoice in December is not in November's worksheet.
	f.invoice(f.custA, "2026-12-01", "", f.line(f.kopi, "1", "45000"))
	c.Do("POST", c.B("/sales/returns"), map[string]any{"invoice_id": f.inv04.ID, "date": "2026-11-08", "reason": "Rusak",
		"items": []map[string]any{{"invoice_line_id": f.inv04.Lines[0].ID, "qty": "2"}}}, &f.ret)
	f.bills(false)

	// 04: DPP 450.000, DPP nilai lain 412.500, PPN 49.500. 01: PPN 120.000.
	eq(t, "inv04 ppn", f.inv04.PPN, money.MustParse("49500"))
	eq(t, "inv01 ppn", f.inv01.PPN, money.MustParse("120000"))
	eq(t, "return ppn", f.ret.PPN, money.MustParse("9900"))

	var ws worksheet
	c.Do("GET", c.B("/vat/periods/2026-11"), nil, &ws)
	outPPN := f.inv04.PPN.Add(f.inv01.PPN).Add(f.invNoTax.PPN)
	eq(t, "output ppn", ws.Output.PPN, outPPN)
	eq(t, "output returns", ws.Output.ReturnPPN, f.ret.PPN)
	eq(t, "output net", ws.Output.NetPPN, outPPN.Sub(f.ret.PPN))
	if len(ws.Output.ByCode) != 2 || ws.Output.ByCode[0].Code != "01" || ws.Output.ByCode[1].Code != "04" || ws.Output.ByCode[1].Count != 2 {
		t.Fatalf("by code %+v", ws.Output.ByCode)
	}
	eq(t, "code 04 ppn net of return", ws.Output.ByCode[1].PPN, f.inv04.PPN.Add(f.invNoTax.PPN).Sub(f.ret.PPN))
	// Input: creditable bills and the expense; the non-creditable bill is cost.
	creditable := f.bill.PPN.Add(f.billNoNSFP.PPN).Add(money.MustParse("550000"))
	eq(t, "input creditable", ws.Input.NetPPN, creditable)
	eq(t, "input non creditable", ws.Input.NonCreditablePPN, f.billNC.PPN)
	eq(t, "net", ws.NetPPN, outPPN.Sub(f.ret.PPN).Sub(creditable))
	if ws.Result != "lebih_bayar" || len(ws.OutDocs) != 4 || len(ws.InDocs) != 4 || ws.Status != "open" {
		t.Fatalf("worksheet %+v", ws)
	}
	// Issues: missing NPWP of a customer, missing NSFP on a creditable bill;
	// the non-creditable bill needs none; the service line has no code.
	if !hasIssue(ws, f.invNoTax.Number, "buyer.tin", "required") || !hasIssue(ws, f.billNoNSFP.Number, "tax_invoice_number", "nsfp_missing") ||
		hasIssue(ws, f.billNC.Number, "tax_invoice_number", "nsfp_missing") || !hasIssue(ws, f.inv01.Number, "lines.0.code", "coretax_code_missing") {
		t.Fatalf("issues %+v", ws.Issues)
	}

	// Report export.
	if st, body := c.Raw("GET", c.B("/vat/periods/2026-11/report?format=xlsx"), nil); st != 200 || !bytes.HasPrefix(body, []byte("PK")) {
		t.Fatalf("report xlsx %d", st)
	}
	if st, body := c.Raw("GET", c.B("/vat/periods/2026-11/report?format=csv"), nil); st != 200 || !strings.Contains(string(body), f.inv04.Number) {
		t.Fatalf("report csv %d %s", st, body)
	}

	// Coretax XML: the whole period fails (customer without NPWP), keyed by invoice number.
	st, body := c.Raw("GET", c.B("/vat/periods/2026-11/coretax.xml"), nil)
	if st != 422 || !strings.Contains(string(body), f.invNoTax.Number+".buyer.tin") {
		t.Fatalf("coretax 422: %d %s", st, body)
	}
	st, body = c.Raw("GET", c.B("/vat/periods/2026-11/coretax.xml?invoice_ids="+f.inv04.ID+","+f.inv01.ID), nil)
	if st != 200 || !strings.Contains(string(body), "<TaxInvoiceBulk") || !strings.Contains(string(body), "<RefDesc>"+f.inv01.Number+"</RefDesc>") ||
		!strings.Contains(string(body), "<Unit>UM.0021</Unit>") || !strings.Contains(string(body), "<BuyerTin>0012345678901000</BuyerTin>") {
		t.Fatalf("coretax xml: %d %s", st, body)
	}
	xmllint(t, "TaxInvoice.notulen.xsd", body)

	// Close: editing or voiding a November VAT document is refused.
	var row vat.PeriodRow
	c.Do("POST", c.B("/vat/periods/2026-11/close"), nil, &row)
	if row.Status != "reported" || !strings.HasPrefix(row.Number, "PPN/") || !row.NetPPN.Equal(ws.NetPPN) {
		t.Fatalf("closed %+v", row)
	}
	if st, _ := c.Raw("POST", c.B("/vat/periods/2026-11/close"), nil); st != 409 {
		t.Fatalf("close twice %d", st)
	}
	// The accountant portfolio shows the last closed period.
	var pfr struct {
		Businesses []struct {
			LastVATPeriodClosed *string `json:"last_vat_period_closed"`
		} `json:"businesses"`
	}
	c.Do("GET", "/api/v1/me/portfolio", nil, &pfr)
	pf := pfr.Businesses
	if len(pf) != 1 || pf[0].LastVATPeriodClosed == nil || *pf[0].LastVATPeriodClosed != "2026-11" {
		t.Fatalf("portfolio %+v", pf)
	}
	edit := map[string]any{"contact_id": f.custB, "date": "2026-11-04", "transaction_code": "01", "lines": []any{f.line(f.jasa, "2", "1000000")}}
	if st, body := c.Raw("PUT", c.B("/sales/invoices/"+f.inv01.ID), edit); st != 409 || !strings.Contains(string(body), "vat_period_closed") {
		t.Fatalf("edit in closed period: %d %s", st, body)
	}
	if st, _ := c.Raw("POST", c.B("/sales/invoices/"+f.inv01.ID+"/void"), nil); st != 409 {
		t.Fatalf("void in closed period: %d", st)
	}
	if st, _ := c.Raw("POST", c.B("/sales/invoices"), map[string]any{"contact_id": f.custA, "date": "2026-11-30", "lines": []any{f.line(f.kopi, "1", "45000")}}); st != 409 {
		t.Fatalf("new invoice in closed period: %d", st)
	}
	if st, _ := c.Raw("POST", c.B("/expenses"), map[string]any{"date": "2026-11-11", "pay_from_account_id": f.acct["1-1101"],
		"lines": []map[string]any{{"account_id": f.acct["6-1007"], "amount": "100000", "tax_ids": []string{f.tax["PPN12"]}}}}); st != 409 {
		t.Fatalf("expense with PPN in closed period: %d", st)
	}
	// Without VAT the month stays open.
	c.Do("POST", c.B("/expenses"), map[string]any{"date": "2026-11-11", "pay_from_account_id": f.acct["1-1101"],
		"lines": []map[string]any{{"account_id": f.acct["6-1007"], "amount": "100000"}}}, nil)
	// The faktur number can still be recorded.
	c.Do("PUT", c.B("/sales/invoices/"+f.inv01.ID+"/faktur"), map[string]any{"nsfp": "04002600000000002", "date": "2026-11-04"}, nil)
	var periods []vat.PeriodRow
	c.Do("GET", c.B("/vat/periods"), nil, &periods)
	if len(periods) != 1 || periods[0].Period != "2026-11" {
		t.Fatalf("periods %+v", periods)
	}

	// Reopen, then the edit goes through.
	c.Do("POST", c.B("/vat/periods/2026-11/reopen"), nil, &row)
	if row.Status != "open" {
		t.Fatalf("reopened %+v", row)
	}
	c.Do("PUT", c.B("/sales/invoices/"+f.inv01.ID), edit, nil)
	c.Do("GET", c.B("/vat/periods/2026-11"), nil, &ws)
	eq(t, "output after edit", ws.Output.PPN, outPPN.Add(money.MustParse("120000")))
}

func TestFakturImportAndInputReconciliation(t *testing.T) {
	f := setup(t)
	c := f.c
	f.inv04 = f.invoice(f.custA, "2026-11-03", "", f.line(f.kopi, "10", "45000"))
	f.inv01 = f.invoice(f.custB, "2026-11-04", "01", f.line(f.jasa, "1", "1000000"))
	f.bills(false)

	csv := "Daftar Faktur Keluaran\n" +
		"NPWP Pembeli,Nomor Faktur Pajak,Tanggal Faktur Pajak,Status Faktur,Referensi\n" +
		"0012345678901000,04002600000000011,04/11/2026,APPROVED," + f.inv04.Number + "\n" +
		"0987654321098765,04002600000000012,05/11/2026,APPROVED,INV/1999/01/0001\n" +
		"0987654321098765,bukan-nomor,05/11/2026,APPROVED," + f.inv01.Number + "\n"
	st, body := c.Upload(c.B("/vat/periods/2026-11/faktur-numbers"), "file", "faktur.csv", []byte(csv), nil)
	var res vat.FakturImportResult
	if st != 200 || json.Unmarshal(body, &res) != nil || res.Updated != 1 || res.NotFound != 1 || res.Invalid != 1 {
		t.Fatalf("import %d %s", st, body)
	}
	var inv struct {
		FakturNumber string `json:"faktur_number"`
		FakturDate   string `json:"faktur_date"`
		FakturStatus string `json:"faktur_status"`
	}
	c.Do("GET", c.B("/sales/invoices/"+f.inv04.ID), nil, &inv)
	if inv.FakturNumber != "04002600000000011" || inv.FakturDate != "2026-11-04" || inv.FakturStatus != "approved" {
		t.Fatalf("invoice faktur %+v", inv)
	}
	// Invoices with a number are left out of the default export.
	st, body = c.Raw("GET", c.B("/vat/periods/2026-11/coretax.xml"), nil)
	if st != 200 || strings.Contains(string(body), f.inv04.Number) || !strings.Contains(string(body), f.inv01.Number) {
		t.Fatalf("default export %d %s", st, body)
	}
	if st, _ := c.Raw("PUT", c.B("/sales/invoices/"+f.inv01.ID+"/faktur"), map[string]any{"nsfp": "x"}); st != 422 {
		t.Fatalf("invalid nsfp %d", st)
	}

	// Coretax input VAT list: the bill by number, the expense by seller and
	// amount, one row unknown to the books; the bill without NSFP is missing in Coretax.
	in := "NPWP Penjual,Nama Penjual,Nomor Faktur Pajak,Tanggal Faktur Pajak,Harga Jual/DPP,DPP Nilai Lain,PPN,PPnBM\n" +
		"0111222333444555,PT Sumber Makmur,04002600000099999,05/11/2026,1500000,1375000," + f.bill.PPN.String() + ",0\n" +
		"0333444555666777,Konsultan Pajak,04002600000000077,10/11/2026,5000000,4583333,550000,0\n" +
		"0999888777666555,PT Lain,04002600000000088,12/11/2026,100000,91666,11000,0\n"
	st, body = c.Upload(c.B("/vat/periods/2026-11/input-reconciliation"), "file", "pajak_masukan.csv", []byte(in), nil)
	var rec vat.Reconciliation
	if st != 200 || json.Unmarshal(body, &rec) != nil {
		t.Fatalf("recon %d %s", st, body)
	}
	if len(rec.Matched) != 2 || rec.Matched[0].By != "nsfp" || rec.Matched[0].Document.ID.String() != f.bill.ID || rec.Matched[0].AmountMismatch ||
		rec.Matched[1].By != "seller_amount" || rec.Matched[1].Document.ID.String() != f.exp.ID {
		t.Fatalf("matched %s", body)
	}
	if len(rec.MissingInBooks) != 1 || rec.MissingInBooks[0].NSFP != "04002600000000088" {
		t.Fatalf("missing in books %s", body)
	}
	if len(rec.MissingInCoretax) != 1 || rec.MissingInCoretax[0].ID.String() != f.billNoNSFP.ID {
		t.Fatalf("missing in coretax %s", body)
	}
}

func TestPPhWithholdingsAndBPPU(t *testing.T) {
	f := setup(t)
	c := f.c
	f.bills(true)
	var list []vat.Withholding
	c.Do("GET", c.B("/pph/withholdings?month=2026-11"), nil, &list)
	if len(list) != 2 || list[0].SourceType != "purchase_bill" || list[1].SourceType != "expense" || list[0].ObjectCode == "" {
		t.Fatalf("withholdings %+v", list)
	}
	c.Do("GET", c.B("/pph/withholdings?month=2026-11&kind=pph23&missing_slip=1"), nil, &list)
	if len(list) != 2 {
		t.Fatalf("filtered %+v", list)
	}
	var prepaid []vat.Withholding
	c.Do("GET", c.B("/pph/prepaid?from=2026-11-01&to=2026-11-30"), nil, &prepaid)
	if len(prepaid) != 0 {
		t.Fatalf("prepaid %+v", prepaid)
	}
	st, body := c.Raw("GET", c.B("/pph/bppu.xml?month=2026-11"), nil)
	if st != 200 || strings.Count(string(body), "<Bpu>") != 2 || !strings.Contains(string(body), "<CounterpartTin>0333444555666777</CounterpartTin>") ||
		!strings.Contains(string(body), "<Document>PaymentProof</Document>") || !strings.Contains(string(body), "<TIN>0012345678901234</TIN>") {
		t.Fatalf("bppu %d %s", st, body)
	}
	xmllint(t, "BpuBulk.xsd", body)
	if st, _ := c.Raw("GET", c.B("/pph/bppu.xml?month=2026-10"), nil); st != 409 {
		t.Fatalf("empty month %d", st)
	}
	// A counterpart without NPWP is a 422 keyed by document number.
	if _, err := c.Deps.Pool.Exec(context.Background(), `UPDATE contacts SET tax_id_number = '' WHERE id = $1`, f.vendor); err != nil {
		t.Fatal(err)
	}
	st, body = c.Raw("GET", c.B("/pph/bppu.xml?month=2026-11"), nil)
	if st != 422 || !strings.Contains(string(body), f.exp.Number+".PPH23.counterpart_tin") {
		t.Fatalf("bppu 422 %d %s", st, body)
	}
	if st, body := c.Raw("GET", c.B("/pph/summary?month=2026-11&format=csv"), nil); st != 200 || !strings.Contains(string(body), "24-104-03") {
		t.Fatalf("summary %d %s", st, body)
	}
}

func TestActionSources(t *testing.T) {
	actions.Now = func() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { actions.Now = time.Now })
	f := setup(t)
	c := f.c
	f.inv04 = f.invoice(f.custA, "2026-11-03", "", f.line(f.kopi, "10", "45000"))
	f.bills(true)
	if _, err := c.Deps.Pool.Exec(context.Background(), `INSERT INTO payment_claims (business_id, invoice_id, payer_name, amount, paid_date)
		VALUES ($1, $2, 'Budi', 100000, '2026-12-17')`, c.BusinessID, f.inv04.ID); err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Key    string   `json:"key"`
		Source string   `json:"source"`
		Count  int      `json:"count"`
		Amount *money.D `json:"amount"`
	}
	c.Do("GET", c.B("/actions"), nil, &list)
	got := map[string]int{}
	for _, a := range list {
		got[a.Source] = a.Count
	}
	for _, s := range []string{"receivables_overdue", "payables_overdue", "payment_claims", "vat_period_due", "withholding_slips_missing"} {
		if _, ok := got[s]; !ok {
			t.Fatalf("missing action %s in %+v", s, list)
		}
	}
	if got["withholding_slips_missing"] != 2 || got["payment_claims"] != 1 || got["receivables_overdue"] != 1 {
		t.Fatalf("counts %+v", got)
	}
	c.Do("POST", c.B("/vat/periods/2026-11/close"), nil, nil)
	c.Do("GET", c.B("/actions"), nil, &list)
	for _, a := range list {
		if a.Source == "vat_period_due" {
			t.Fatal("vat_period_due after closing")
		}
	}
}

func TestCoretaxExportSplitsIntoZip(t *testing.T) {
	defer vat.SetChunkSize(1)()
	f := setup(t)
	a := f.invoice(f.custA, "2026-11-03", "", f.line(f.kopi, "1", "45000"))
	b := f.invoice(f.custB, "2026-11-04", "01", f.line(f.jasa, "1", "1000000"))
	st, body := f.c.Raw("GET", f.c.B("/vat/periods/2026-11/coretax.xml?invoice_ids="+a.ID+","+b.ID), nil)
	if st != 200 {
		t.Fatalf("zip %d %s", st, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 2 || zr.File[1].Name != "faktur_keluaran_2026-11_2.xml" {
		t.Fatalf("zip: %v %+v", err, zr)
	}
}
