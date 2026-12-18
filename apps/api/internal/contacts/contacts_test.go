package contacts_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestNormalizeTaxIdentity(t *testing.T) {
	cases := []struct {
		in            contacts.TaxIdentity
		number, nitku string
		errField      string
	}{
		{contacts.TaxIdentity{TaxIDNumber: "01.234.567.8-901.000"}, "0012345678901000", "0012345678901000000000", ""},
		{contacts.TaxIdentity{TaxIDNumber: "1234567890123456"}, "1234567890123456", "1234567890123456000000", ""},
		{contacts.TaxIdentity{TaxIDNumber: "1234567890123456", NITKU: "1234567890123456000001"}, "1234567890123456", "1234567890123456000001", ""},
		{contacts.TaxIdentity{TaxIDType: "NIK", TaxIDNumber: "3171 0101 0101 0001"}, "3171010101010001", "3171010101010001000000", ""},
		{contacts.TaxIdentity{TaxIDNumber: "123"}, "123", "", "tax_id_number"},
		{contacts.TaxIdentity{TaxIDNumber: "1234567890123456", NITKU: "12"}, "1234567890123456", "12", "nitku"},
		{contacts.TaxIdentity{TaxIDType: "PASSPORT", TaxIDNumber: "X1234567"}, "X1234567", "", ""},
		{contacts.TaxIdentity{TaxIDType: "SSN"}, "", "", "tax_id_type"},
	}
	for i, c := range cases {
		ti := c.in
		errs := contacts.NormalizeTaxIdentity(&ti, false)
		if c.errField != "" {
			if errs[c.errField] == "" {
				t.Errorf("case %d: want error on %s, got %v", i, c.errField, errs)
			}
			continue
		}
		if len(errs) > 0 || ti.TaxIDNumber != c.number || ti.NITKU != c.nitku {
			t.Errorf("case %d: got %q %q %v", i, ti.TaxIDNumber, ti.NITKU, errs)
		}
	}
}

type contact struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	TaxIDNumber string `json:"tax_id_number"`
	Nitku       string `json:"nitku"`
	IsCustomer  bool   `json:"is_customer"`
	IsSupplier  bool   `json:"is_supplier"`
	IsArchived  bool   `json:"is_archived"`
	SalesCode   string `json:"sales_transaction_code"`
}

func TestContactEndpoints(t *testing.T) {
	c := apitest.New(t)
	var cust contact
	c.Do("POST", c.B("/contacts"), map[string]any{
		"name": "PT Maju Jaya", "is_customer": true, "tax_id_number": "01.234.567.8-901.000", "emails": []string{"ap@maju.test"},
	}, &cust)
	if cust.Code != "C-0001" || cust.TaxIDNumber != "0012345678901000" || cust.Nitku != "0012345678901000000000" || cust.SalesCode != "04" {
		t.Fatalf("customer: %+v", cust)
	}
	var sup contact
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "CV Sumber", "is_supplier": true}, &sup)
	if sup.Code != "V-0001" {
		t.Fatalf("supplier code %s", sup.Code)
	}
	var both contact
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Toko Dua Arah", "is_customer": true, "is_supplier": true}, &both)
	if both.Code != "C-0002" {
		t.Fatalf("both code %s", both.Code)
	}

	// Validation and duplicate code.
	if st, _ := c.Raw("POST", c.B("/contacts"), map[string]any{"name": "X", "is_customer": true, "tax_id_number": "123"}); st != 422 {
		t.Fatalf("bad npwp: %d", st)
	}
	if st, _ := c.Raw("POST", c.B("/contacts"), map[string]any{"name": "X"}); st != 422 {
		t.Fatalf("no type: %d", st)
	}
	if st, _ := c.Raw("POST", c.B("/contacts"), map[string]any{"name": "X", "is_customer": true, "code": "C-0001"}); st != 409 {
		t.Fatalf("dup code: %d", st)
	}

	// Search and type filter.
	var list []contact
	c.Do("GET", c.B("/contacts?q=maju"), nil, &list)
	if len(list) != 1 || list[0].ID != cust.ID {
		t.Fatalf("search: %+v", list)
	}
	c.Do("GET", c.B("/contacts?type=supplier"), nil, &list)
	if len(list) != 2 {
		t.Fatalf("suppliers: %d", len(list))
	}

	// Update keeps the code when blank.
	var upd contact
	c.Do("PUT", c.B("/contacts/"+cust.ID), map[string]any{"name": "PT Maju Jaya Abadi", "is_customer": true, "tax_id_number": "0012345678901000"}, &upd)
	if upd.Code != "C-0001" || upd.Name != "PT Maju Jaya Abadi" {
		t.Fatalf("update: %+v", upd)
	}

	// Balance from a journal tagged with the contact.
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	ids := map[string]string{}
	for _, a := range accts {
		ids[a.Code] = a.ID
	}
	c.Do("POST", c.B("/journals"), map[string]any{"date": "2026-12-01", "lines": []map[string]any{
		{"account_id": ids["1-1200"], "debit": "1110000", "credit": "0", "contact_id": cust.ID},
		{"account_id": ids["4-1000"], "debit": "0", "credit": "1110000"}}}, nil)
	var bal struct{ Receivable, Payable, Net string }
	c.Do("GET", c.B("/contacts/"+cust.ID+"/balance"), nil, &bal)
	if bal.Receivable != "1110000" || bal.Net != "1110000" {
		t.Fatalf("balance %+v", bal)
	}
	var led struct {
		Closing string
		Lines   []struct{ Debit string }
	}
	c.Do("GET", c.B("/contacts/"+cust.ID+"/ledger?from=2026-12-01&to=2026-12-31"), nil, &led)
	if len(led.Lines) != 1 || led.Closing != "1110000" {
		t.Fatalf("ledger %+v", led)
	}

	// A contact with transactions can't be deleted; one without can.
	if st, _ := c.Raw("DELETE", c.B("/contacts/"+cust.ID), nil); st != 409 {
		t.Fatalf("delete used contact: %d", st)
	}
	c.Do("DELETE", c.B("/contacts/"+sup.ID), nil, nil)
	if st, _ := c.Raw("GET", c.B("/contacts/"+sup.ID), nil); st != 404 {
		t.Fatalf("deleted contact: %d", st)
	}
}
