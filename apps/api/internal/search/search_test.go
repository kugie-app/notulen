package search_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type res struct {
	Results []struct{ Type, ID, Title, Subtitle string }
}

func TestSearch(t *testing.T) {
	c := apitest.New(t)
	var ct struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Arutala Coffee", "is_customer": true}, &ct)
	c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": ct.ID, "date": "2026-12-01",
		"lines": []map[string]any{{"description": "Kopi", "qty": "1", "unit_price": "100000", "tax_ids": []string{}}}}, nil)

	var r res
	c.Do("GET", c.B("/search?q=arutala"), nil, &r)
	kinds := map[string]bool{}
	for _, x := range r.Results {
		kinds[x.Type] = true
	}
	if !kinds["contact"] || !kinds["invoice"] {
		t.Fatalf("results %+v", r.Results)
	}
	c.Do("GET", c.B("/search?q=Piutang"), nil, &r)
	if len(r.Results) == 0 || r.Results[0].Type != "account" {
		t.Fatalf("account search %+v", r.Results)
	}
	c.Do("GET", c.B("/search?q=a"), nil, &r)
	if len(r.Results) != 0 {
		t.Fatal("one letter searched")
	}

	// Another business never sees these rows.
	other := apitest.New(t)
	other.Do("GET", other.B("/search?q=arutala"), nil, &r)
	if len(r.Results) != 0 {
		t.Fatalf("leak %+v", r.Results)
	}
}
