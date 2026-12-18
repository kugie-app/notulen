package contacts_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestContactListBalancesAndCounts(t *testing.T) {
	c := apitest.New(t)
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	ids := map[string]string{}
	for _, a := range accts {
		ids[a.Code] = a.ID
	}
	var cust, both, emp struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Pelanggan A", "is_customer": true}, &cust)
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Mitra B", "is_customer": true, "is_supplier": true}, &both)
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Karyawan C", "is_employee": true}, &emp)
	var old struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Lama D", "is_supplier": true}, &old)
	c.Do("PUT", c.B("/contacts/"+old.ID), map[string]any{"name": "Lama D", "is_supplier": true, "is_archived": true}, nil)

	c.Do("POST", c.B("/journals"), map[string]any{"date": "2026-12-01", "lines": []map[string]any{
		{"account_id": ids["1-1200"], "debit": "500000", "credit": "0", "contact_id": cust.ID},
		{"account_id": ids["2-1000"], "debit": "0", "credit": "200000", "contact_id": both.ID},
		{"account_id": ids["4-1000"], "debit": "0", "credit": "300000"}}}, nil)

	type row struct {
		ID             string
		Receivable     string  `json:"receivable"`
		Payable        string  `json:"payable"`
		LastActivityAt *string `json:"last_activity_at"`
	}
	var rows []row
	c.Do("GET", c.B("/contacts"), nil, &rows)
	got := map[string]row{}
	for _, r := range rows {
		got[r.ID] = r
	}
	if r := got[cust.ID]; r.Receivable != "500000" || r.Payable != "0" || r.LastActivityAt == nil {
		t.Fatalf("customer: %+v", r)
	}
	if r := got[both.ID]; r.Payable != "200000" || r.Receivable != "0" {
		t.Fatalf("both: %+v", r)
	}
	if r := got[emp.ID]; r.LastActivityAt != nil || r.Receivable != "0" {
		t.Fatalf("employee: %+v", r)
	}

	var withCounts struct {
		Rows   []row
		Counts struct{ All, Customers, Suppliers, Employees, Archived int }
	}
	c.Do("GET", c.B("/contacts?with_counts=1&type=customer"), nil, &withCounts)
	k := withCounts.Counts
	if len(withCounts.Rows) != 2 || k.All != 3 || k.Customers != 2 || k.Suppliers != 1 || k.Employees != 1 || k.Archived != 1 {
		t.Fatalf("with counts: %+v", withCounts)
	}
}
