package assets_test

import (
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestAssetListDetailAndExports(t *testing.T) {
	c := apitest.New(t)
	var cats []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		UsageCount int    `json:"usage_count"`
	}
	c.Do("GET", c.B("/asset-categories"), nil, &cats)
	catID := ""
	for _, x := range cats {
		if x.Name == "Komputer" {
			catID = x.ID
		}
	}
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	bank := ""
	for _, a := range accts {
		if a.Code == "1-1101" {
			bank = a.ID
		}
	}
	var supplier struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "Toko Komputer", "is_supplier": true}, &supplier)
	var laptop, printer struct{ ID string }
	c.Do("POST", c.B("/assets"), map[string]any{"name": "Laptop", "category_id": catID, "acquisition_date": "2026-01-10", "cost": "4800000",
		"acquisition_mode": "credit", "credit_account_id": bank, "contact_id": supplier.ID}, &laptop)
	c.Do("POST", c.B("/assets"), map[string]any{"name": "Printer", "category_id": catID, "acquisition_date": "2026-02-10", "cost": "1200000",
		"acquisition_mode": "credit", "credit_account_id": bank}, &printer)

	c.Do("GET", c.B("/asset-categories"), nil, &cats)
	for _, x := range cats {
		if x.ID == catID && x.UsageCount != 2 {
			t.Fatalf("usage count: %+v", x)
		}
	}

	type detail struct {
		HasPosted        bool   `json:"has_posted_depreciation"`
		CategoryName     string `json:"category_name"`
		ContactName      string `json:"contact_name"`
		AssetAccountName string `json:"asset_account_name"`
		CreditAccount    string `json:"credit_account_name"`
	}
	var d detail
	c.Do("GET", c.B("/assets/"+laptop.ID), nil, &d)
	if d.HasPosted || d.CategoryName != "Komputer" || d.ContactName != "Toko Komputer" || d.AssetAccountName == "" || !strings.HasPrefix(d.CreditAccount, "1-1101") {
		t.Fatalf("detail: %+v", d)
	}

	// Lock January: the laptop's first due month is locked.
	c.Do("PUT", c.B("/lock-date"), map[string]any{"lock_date": "2026-01-31"}, nil)
	var due struct {
		Assets []struct {
			AssetID string `json:"asset_id"`
			Locked  bool   `json:"locked"`
		} `json:"assets"`
	}
	c.Do("GET", c.B("/assets/depreciation/due?through=2026-03"), nil, &due)
	if len(due.Assets) != 2 {
		t.Fatalf("due: %+v", due)
	}
	for _, a := range due.Assets {
		if (a.AssetID == laptop.ID) != a.Locked {
			t.Fatalf("locked flag: %+v", due)
		}
	}
	c.Do("PUT", c.B("/lock-date"), map[string]any{"lock_date": nil}, nil)
	c.Do("POST", c.B("/assets/depreciation/run"), map[string]any{"through": "2026-03"}, nil)
	c.Do("GET", c.B("/assets/"+laptop.ID), nil, &d)
	if !d.HasPosted {
		t.Fatalf("posted flag: %+v", d)
	}

	var plain []struct{ Name string }
	c.Do("GET", c.B("/assets?q=lap"), nil, &plain)
	if len(plain) != 1 || plain[0].Name != "Laptop" {
		t.Fatalf("search: %+v", plain)
	}
	var paged struct {
		Rows   []struct{ Name string }
		Total  int
		Counts map[string]int
	}
	c.Do("GET", c.B("/assets?limit=1&offset=1&status=active"), nil, &paged)
	if paged.Total != 2 || len(paged.Rows) != 1 || paged.Counts["all"] != 2 || paged.Counts["active"] != 2 || paged.Counts["disposed"] != 0 {
		t.Fatalf("paged: %+v", paged)
	}

	for _, path := range []string{"/assets/reports/register?format=csv&as_of=2026-12-31", "/assets/reports/fiscal?format=xlsx&year=2026"} {
		st, body := c.Raw("GET", c.B(path), nil)
		if st != 200 || len(body) == 0 {
			t.Fatalf("%s: %d %s", path, st, body)
		}
		if strings.Contains(path, "csv") && !strings.Contains(string(body), "Laptop") {
			t.Fatalf("register csv: %s", body)
		}
	}
}
