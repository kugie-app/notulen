package expenses_test

import (
	"net/http"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestExpenseEndpoints(t *testing.T) {
	c := apitest.New(t)
	var accts []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	c.Do("GET", c.B("/accounts"), nil, &accts)
	a := map[string]string{}
	for _, x := range accts {
		a[x.Code] = x.ID
	}
	var taxes []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	tx := map[string]string{}
	for _, x := range taxes {
		tx[x.Code] = x.ID
	}
	var contact struct {
		ID string `json:"id"`
	}
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Penyedia Jasa", "is_supplier": true}, &contact)

	if st, body := c.Raw("POST", c.B("/expenses"), map[string]any{"date": "2026-12-10", "lines": []any{}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("invalid %d %s", st, body)
	}
	type exp struct {
		ID           string `json:"id"`
		Number       string `json:"number"`
		Status       string `json:"status"`
		Total        string `json:"total"`
		AmountDue    string `json:"amount_due"`
		Withholdings []struct {
			ID     string `json:"id"`
			Amount string `json:"amount"`
		} `json:"withholdings"`
	}
	var e exp
	c.Do("POST", c.B("/expenses"), map[string]any{"date": "2026-12-10", "contact_id": contact.ID, "pay_from_account_id": a["1-1101"],
		"lines": []map[string]any{{"account_id": a["6-1007"], "amount": "5000000", "tax_ids": []string{tx["PPN12"], tx["PPH23-KONSULTAN"]}}}}, &e)
	if e.Total != "5550000" || e.AmountDue != "5450000" || len(e.Withholdings) != 1 || e.Withholdings[0].Amount != "100000" {
		t.Fatalf("expense %+v", e)
	}
	c.Do("PUT", c.B("/expense-withholdings/"+e.Withholdings[0].ID+"/slip"), map[string]any{"slip_number": "BP-1", "slip_date": "2026-12-11"}, nil)
	c.Do("PUT", c.B("/expenses/"+e.ID), map[string]any{"date": "2026-12-10", "pay_from_account_id": a["1-1101"],
		"lines": []map[string]any{{"account_id": a["6-1007"], "amount": "100000"}}}, &e)
	if e.Total != "100000" {
		t.Fatalf("updated %+v", e)
	}
	c.Do("GET", c.B("/expenses/"+e.ID), nil, nil)
	c.Do("POST", c.B("/expenses/"+e.ID+"/void"), nil, &e)
	if e.Status != "void" {
		t.Fatalf("void %+v", e)
	}

	// Pay later + payment.
	var later exp
	c.Do("POST", c.B("/expenses"), map[string]any{"date": "2026-12-01", "contact_id": contact.ID, "pay_later": true, "due_date": "2026-12-31",
		"lines": []map[string]any{{"account_id": a["6-1002"], "amount": "300000"}}}, &later)
	var paid struct {
		Status   string `json:"status"`
		Payments []struct {
			ID string `json:"id"`
		} `json:"payments"`
	}
	c.Do("POST", c.B("/expenses/"+later.ID+"/payments"), map[string]any{"date": "2026-12-05", "account_id": a["1-1001"], "amount": "300000"}, &paid)
	if paid.Status != "paid" || len(paid.Payments) != 1 {
		t.Fatalf("paid %+v", paid)
	}
	c.Do("POST", c.B("/expense-payments/"+paid.Payments[0].ID+"/void"), nil, nil)

	var list []map[string]any
	c.Do("GET", c.B("/expenses?status=open&from=2026-12-01&to=2026-12-31"), nil, &list)
	if len(list) != 1 {
		t.Fatalf("open list %d", len(list))
	}
	c.Do("GET", c.B("/expenses/report?from=2026-12-01&to=2026-12-31&group_by=payee"), nil, nil)
	if st, _ := c.Raw("GET", c.B("/expenses/report?format=pdf&from=2026-12-01&to=2026-12-31"), nil); st != http.StatusOK {
		t.Fatalf("pdf %d", st)
	}

	// Recurring templates.
	var rec struct {
		ID      string `json:"id"`
		NextRun string `json:"next_run"`
	}
	tmpl := map[string]any{"pay_from_account_id": a["1-1101"], "lines": []map[string]any{{"account_id": a["6-1001"], "amount": "7500000"}}}
	c.Do("POST", c.B("/recurring-expenses"), map[string]any{"name": "Sewa", "day_of_month": 25, "start_date": "2026-12-20", "template": tmpl}, &rec)
	if rec.NextRun[:10] != "2026-12-25" {
		t.Fatalf("next run %s", rec.NextRun)
	}
	c.Do("PUT", c.B("/recurring-expenses/"+rec.ID), map[string]any{"name": "Sewa kantor", "day_of_month": 1, "start_date": "2027-01-01", "template": tmpl}, nil)
	var recs []map[string]any
	c.Do("GET", c.B("/recurring-expenses"), nil, &recs)
	if len(recs) != 1 {
		t.Fatalf("recurring %d", len(recs))
	}
	var made exp
	c.Do("POST", c.B("/recurring-expenses/"+rec.ID+"/run"), map[string]any{"date": "2026-12-25"}, &made)
	if made.Total != "7500000" {
		t.Fatalf("run %+v", made)
	}
	c.Do("DELETE", c.B("/recurring-expenses/"+rec.ID), nil, nil)
}
