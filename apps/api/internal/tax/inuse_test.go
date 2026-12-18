package tax_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestTaxesInUseFlag(t *testing.T) {
	c := apitest.New(t)
	type tx struct {
		ID, Code string
		InUse    bool `json:"in_use"`
	}
	var taxes []tx
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	id := map[string]string{}
	for _, x := range taxes {
		id[x.Code] = x.ID
	}
	if id["PPN12"] == "" {
		t.Fatalf("taxes: %+v", taxes)
	}
	c.Do("POST", c.B("/items"), map[string]any{"name": "Kopi", "type": "service", "sales_tax_id": id["PPN12"]}, nil)
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	for _, x := range taxes {
		if x.ID == id["PPN12"] && !x.InUse {
			t.Fatalf("PPN12 should be in use")
		}
		if x.ID != id["PPN12"] && x.InUse {
			// Seeded tax groups may reference some taxes; nothing else is used.
			var groups []struct {
				TaxIDs []string `json:"tax_ids"`
			}
			c.Do("GET", c.B("/tax-groups"), nil, &groups)
			found := false
			for _, g := range groups {
				for _, gid := range g.TaxIDs {
					found = found || gid == x.ID
				}
			}
			if !found {
				t.Fatalf("%s in use unexpectedly", x.Code)
			}
		}
	}
}
