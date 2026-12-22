package banking_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/banking"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type paySuggestion struct {
	Kind     string `json:"kind"`
	Reason   string `json:"reason"`
	Partial  bool   `json:"partial"`
	Document *struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Number   string `json:"number"`
		Balance  string `json:"balance"`
		Withheld string `json:"withheld"`
	} `json:"document"`
}

type payLine struct {
	ID          string          `json:"id"`
	Status      string          `json:"status"`
	Description string          `json:"description"`
	SourceType  string          `json:"created_source_type"`
	SourceID    string          `json:"created_source_id"`
	Suggestions []paySuggestion `json:"suggestions"`
}

// inbox imports rows "description;amount" dated 2026-12-20 and returns the
// lines by description.
func inbox(t *testing.T, c *apitest.Client, bank string, rows ...string) func(desc string) payLine {
	t.Helper()
	csv := "Tgl;Keterangan;Mutasi\n"
	for _, r := range rows {
		csv += "20-12-2026;" + r + "\n"
	}
	mapping := `{"date":"Tgl","description":"Keterangan","amount":"Mutasi","date_format":"DD-MM-YYYY","decimal_sep":","}`
	if st, body := c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports"), "file", "x.csv", []byte(csv), map[string]string{"mapping": mapping}); st != http.StatusCreated {
		t.Fatalf("import %d %s", st, body)
	}
	return func(desc string) payLine {
		t.Helper()
		var lines []payLine
		c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines"), nil, &lines)
		for _, l := range lines {
			if l.Description == desc {
				return l
			}
		}
		t.Fatalf("no line %q in %+v", desc, lines)
		return payLine{}
	}
}

func pay(l payLine, i int) map[string]any {
	d := l.Suggestions[i].Document
	return map[string]any{"kind": "payment", "document_type": d.Type, "document_id": d.ID}
}

func TestPayOpenDocumentsFromStatement(t *testing.T) {
	c := apitest.New(t)
	a := accounts(t, c)
	bank := a["1-1101"]
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	pph := ""
	for _, x := range taxes {
		if x.Code == "PPH23-TEKNIK" {
			pph = x.ID
		}
	}
	contact := func(name string) string {
		var r struct{ ID string }
		c.Do("POST", c.B("/contacts"), map[string]any{"name": name, "is_customer": true, "is_supplier": true}, &r)
		return r.ID
	}
	type doc struct {
		ID         string
		Number     string
		PaidAmount string `json:"paid_amount"`
		AmountPaid string `json:"amount_paid"`
		Balance    string
		Status     string
	}
	invoice := func(contact, price string, tax ...string) doc {
		var d doc
		if tax == nil {
			tax = []string{}
		}
		c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": contact, "date": "2026-12-01",
			"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": price, "tax_ids": tax}}}, &d)
		return d
	}
	getInvoice := func(id string) (d doc) {
		c.Do("GET", c.B("/sales/invoices/"+id), nil, &d)
		return d
	}

	budi, sinar, makmur := contact("PT Budi Santoso Tbk"), contact("CV Sinar Terang Abadi"), contact("PT Makmur Sentosa")
	byName := invoice(budi, "1000000")
	byNumber := invoice(sinar, "2000000")
	withPPh := invoice(sinar, "5000000", pph) // the customer keeps back 100.000
	part := invoice(makmur, "9000000")
	var bill, exp doc
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": makmur, "date": "2026-12-05", "supplier_invoice_number": "MS-88123",
		"lines": []map[string]any{{"account_id": a["6-1004"], "description": "Sewa", "qty": "1", "unit_price": "750000", "tax_ids": []string{}}}}, &bill)
	c.Do("POST", c.B("/expenses"), map[string]any{"date": "2026-12-01", "contact_id": budi, "pay_later": true, "due_date": "2026-12-31",
		"lines": []map[string]any{{"account_id": a["6-1002"], "amount": "325000"}}}, &exp)

	compactNo := strings.ReplaceAll(byNumber.Number, "/", " ")
	line := inbox(t, c, bank,
		"TRSF E-BANKING CR BUDI SANTOSO;1.000.000",
		"TRSF CR "+compactNo+";2.000.000",
		"BI-FAST CR SINAR TERANG ABA;4.900.000",
		"DP "+part.Number+";4.000.000",
		"TRSF DB MS-88123;-750.000",
		"PEMBAYARAN LISTRIK;-325.000",
		"SETORAN TUNAI;77.000",
	)

	expect := func(desc, typ, id, reason string, partial bool) payLine {
		t.Helper()
		l := line(desc)
		if len(l.Suggestions) == 0 || l.Suggestions[0].Document == nil {
			t.Fatalf("%s: no payment suggestion: %+v", desc, l)
		}
		s := l.Suggestions[0]
		if s.Kind != "payment" || s.Document.Type != typ || s.Document.ID != id || s.Reason != reason || s.Partial != partial {
			t.Fatalf("%s: %+v %+v", desc, s, *s.Document)
		}
		return l
	}
	settle := func(l payLine) payLine {
		t.Helper()
		c.Do("POST", c.B("/bank-statement-lines/"+l.ID+"/create"), pay(l, 0), nil)
		l = line(l.Description)
		if l.Status != "created" {
			t.Fatalf("%s is %s", l.Description, l.Status)
		}
		return l
	}

	l := settle(expect("TRSF E-BANKING CR BUDI SANTOSO", "sales_invoice", byName.ID, "contact", false))
	if d := getInvoice(byName.ID); d.Status != "paid" || l.SourceType != "sales_payment" {
		t.Fatalf("invoice %+v line %+v", d, l)
	}
	// Voiding the payment opens both the invoice and the statement line again.
	c.Do("POST", c.B("/sales/payments/"+l.SourceID+"/void"), nil, nil)
	if l = expect(l.Description, "sales_invoice", byName.ID, "contact", false); l.Status != "unmatched" {
		t.Fatalf("after void %+v", l)
	}

	settle(expect("TRSF CR "+compactNo, "sales_invoice", byNumber.ID, "reference", false))

	// The net amount pays the whole invoice: the PPh is recorded with it.
	l = settle(expect("BI-FAST CR SINAR TERANG ABA", "sales_invoice", withPPh.ID, "contact", false))
	var p struct{ Amount, Applied, Withholding string }
	c.Do("GET", c.B("/sales/payments/"+l.SourceID), nil, &p)
	if d := getInvoice(withPPh.ID); d.Status != "paid" || p.Amount != "4900000" || p.Applied != "5000000" || p.Withholding != "100000" {
		t.Fatalf("invoice %+v payment %+v", d, p)
	}

	settle(expect("DP "+part.Number, "sales_invoice", part.ID, "reference", true))
	if d := getInvoice(part.ID); d.Balance != "5000000" {
		t.Fatalf("partial %+v", d)
	}

	l = expect("TRSF DB MS-88123", "purchase_bill", bill.ID, "reference", false)
	body := pay(l, 0)
	settle(l)
	if c.Do("GET", c.B("/purchase-bills/"+bill.ID), nil, &bill); bill.Status != "paid" {
		t.Fatalf("bill %+v", bill)
	}
	// Only the amount fits, and a settled bill is not offered for it.
	l = expect("PEMBAYARAN LISTRIK", "expense", exp.ID, "amount", false)
	if st, b := c.Raw("POST", c.B("/bank-statement-lines/"+l.ID+"/create"), body); st != http.StatusConflict || !strings.Contains(string(b), "document_not_open") {
		t.Fatalf("paying a paid bill: %d %s", st, b)
	}
	settle(l)
	if c.Do("GET", c.B("/expenses/"+exp.ID), nil, &exp); exp.Status != "paid" {
		t.Fatalf("expense %+v", exp)
	}

	l = line("SETORAN TUNAI")
	if len(l.Suggestions) != 0 {
		t.Fatalf("unexpected suggestion %+v", l)
	}
	// Money in can't pay a bill, and a type and id are needed.
	for _, b := range []map[string]any{body, {"kind": "payment", "document_type": "sales_invoice"}, {"kind": "payment"}} {
		if st, res := c.Raw("POST", c.B("/bank-statement-lines/"+l.ID+"/create"), b); st != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d %s", b, st, res)
		}
	}
	// More than what is open is refused, and nothing is recorded.
	small := invoice(budi, "50000")
	if st, b := c.Raw("POST", c.B("/bank-statement-lines/"+l.ID+"/create"), map[string]any{"kind": "payment", "document_type": "sales_invoice", "document_id": small.ID}); st != http.StatusConflict || !strings.Contains(string(b), "exceeds_open_amount") {
		t.Fatalf("too much: %d %s", st, b)
	}
	if d := getInvoice(small.ID); d.Balance != "50000" || line("SETORAN TUNAI").Status != "unmatched" {
		t.Fatalf("after refusal %+v", d)
	}

	// Every journal still balances, and AR holds only what is open.
	var diff string
	if err := c.Deps.Pool.QueryRow(context.Background(), `SELECT COALESCE(sum(debit - credit), 0)::numeric(20,2)::text FROM journal_lines WHERE business_id = $1`, c.BusinessID).Scan(&diff); err != nil || diff != "0.00" {
		t.Fatalf("books %s %v", diff, err)
	}
}

// A payment already in the books is matched, not recorded a second time.
func TestBookedPaymentRanksAboveOpenDocument(t *testing.T) {
	c := apitest.New(t)
	bank := accounts(t, c)["1-1101"]
	var ct struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Budi Santoso", "is_customer": true}, &ct)
	ids := []string{}
	for range 2 {
		var inv struct{ ID string }
		c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": ct.ID, "date": "2026-12-01",
			"lines": []map[string]any{{"description": "Langganan", "qty": "1", "unit_price": "600000", "tax_ids": []string{}}}}, &inv)
		ids = append(ids, inv.ID)
	}
	c.Do("POST", c.B("/sales/payments"), map[string]any{"contact_id": ct.ID, "date": "2026-12-18", "account_id": bank,
		"lines": []map[string]any{{"invoice_id": ids[0], "amount": "600000"}}}, nil)
	l := inbox(t, c, bank, "TRSF CR BUDI SANTOSO;600.000")("TRSF CR BUDI SANTOSO")
	if len(l.Suggestions) != 2 || l.Suggestions[0].Kind != "match" || l.Suggestions[1].Kind != "payment" || l.Suggestions[1].Document.ID != ids[1] {
		t.Fatalf("%+v", l.Suggestions)
	}
}

// Someone who only works on the bank neither sees nor pays invoices.
func TestPaymentSuggestionsNeedSalesAccess(t *testing.T) {
	c := apitest.New(t)
	bank := accounts(t, c)["1-1101"]
	var ct, inv struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Budi Santoso", "is_customer": true}, &ct)
	c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": ct.ID, "date": "2026-12-01",
		"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": "600000", "tax_ids": []string{}}}}, &inv)
	l := inbox(t, c, bank, "TRSF CR BUDI SANTOSO;600.000")("TRSF CR BUDI SANTOSO")
	if len(l.Suggestions) != 1 {
		t.Fatalf("owner sees %+v", l.Suggestions)
	}

	ctx, pool := context.Background(), c.Deps.Pool
	var user uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT user_id FROM memberships WHERE business_id = $1`, c.BusinessID).Scan(&user); err != nil {
		t.Fatal(err)
	}
	b, err := tenancy.Load(ctx, pool, c.BusinessID, user)
	if err != nil {
		t.Fatal(err)
	}
	b.Grants = tenancy.Grants{tenancy.ModBank: {tenancy.View, tenancy.Create, tenancy.Edit}, tenancy.ModSales: {tenancy.View}}
	ctx = tenancy.With(ctx, b)
	id, doc := uuid.MustParse(l.ID), uuid.MustParse(inv.ID)
	if s, err := banking.Suggest(ctx, pool, id); err != nil || len(s) != 0 {
		t.Fatalf("suggestions %+v %v", s, err)
	}
	err = dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := banking.CreateFromLine(ctx, tx, id, banking.CreateInput{Kind: "payment", DocumentType: banking.DocInvoice, DocumentID: &doc})
		return err
	})
	if err != httpjson.ErrForbidden {
		t.Fatalf("pay without access: %v", err)
	}
}

func TestMCPPayFromStatement(t *testing.T) {
	c := apitest.New(t)
	bank := accounts(t, c)["1-1101"]
	var ct, inv struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Budi Santoso", "is_customer": true}, &ct)
	c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": ct.ID, "date": "2026-12-01",
		"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": "600000", "tax_ids": []string{}}}}, &inv)
	l := inbox(t, c, bank, "TRSF CR BUDI SANTOSO;600.000")("TRSF CR BUDI SANTOSO")
	callTool(t, c, "categorize_statement_line", map[string]any{"line_id": l.ID, "action": "payment", "document_type": "sales_invoice", "document_id": inv.ID})
	var got struct{ Status string }
	if c.Do("GET", c.B("/sales/invoices/"+inv.ID), nil, &got); got.Status != "paid" {
		t.Fatalf("invoice %+v", got)
	}
}

// callTool runs an MCP tool as the business owner.
func callTool(t *testing.T, c *apitest.Client, name string, args map[string]any) {
	t.Helper()
	ctx, pool := context.Background(), c.Deps.Pool
	var user uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT user_id FROM memberships WHERE business_id = $1`, c.BusinessID).Scan(&user); err != nil {
		t.Fatal(err)
	}
	b, err := tenancy.Load(ctx, pool, c.BusinessID, user)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range app.MCPTools() {
		if tool.Name == name {
			if _, err := tool.Call(tenancy.With(ctx, b), c.Deps, raw); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return
		}
	}
	t.Fatalf("no tool %s", name)
}
