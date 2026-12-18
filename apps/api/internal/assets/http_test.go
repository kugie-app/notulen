package assets_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestAssetEndpoints(t *testing.T) {
	c := apitest.New(t)

	// Categories are seeded on sign-up.
	var cats []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	c.Do("GET", c.B("/asset-categories"), nil, &cats)
	catID := ""
	for _, x := range cats {
		if x.Name == "Komputer" {
			catID = x.ID
		}
	}
	if len(cats) != 6 || catID == "" {
		t.Fatalf("categories %+v", cats)
	}

	var groups []map[string]any
	c.Do("GET", c.B("/fiscal-asset-groups"), nil, &groups)
	if len(groups) != 7 {
		t.Fatalf("groups %d", len(groups))
	}

	// Validation.
	if st, body := c.Raw("POST", c.B("/assets"), map[string]any{"name": "", "acquisition_date": "2026-01-10", "cost": "0"}); st != http.StatusUnprocessableEntity && st != http.StatusBadRequest {
		t.Fatalf("invalid create: %d %s", st, body)
	}

	var accts []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	c.Do("GET", c.B("/accounts"), nil, &accts)
	bank := ""
	for _, a := range accts {
		if a.Code == "1-1101" {
			bank = a.ID
		}
	}

	var asset struct {
		ID         string `json:"id"`
		Number     string `json:"number"`
		Status     string `json:"status"`
		BookValue  string `json:"book_value"`
		AccumDep   string `json:"accumulated_depreciation"`
		FiscalGrp  string `json:"fiscal_group"`
		UsefulLife int    `json:"useful_life_months"`
	}
	c.Do("POST", c.B("/assets"), map[string]any{
		"name": "Laptop", "category_id": catID, "acquisition_date": "2026-01-10", "cost": "4800000",
		"acquisition_mode": "credit", "credit_account_id": bank, "location": "Kantor",
	}, &asset)
	if asset.Number != "FA/2026/01/0001" || asset.UsefulLife != 48 || asset.FiscalGrp != "kelompok_1" {
		t.Fatalf("created %+v", asset)
	}

	var due struct {
		Assets []struct {
			Months int `json:"months"`
		} `json:"assets"`
	}
	c.Do("GET", c.B("/assets/depreciation/due?through=2026-03"), nil, &due)
	if len(due.Assets) != 1 || due.Assets[0].Months != 3 {
		t.Fatalf("due %+v", due)
	}

	var run struct {
		Through string `json:"through"`
		Total   string `json:"total"`
		Posted  []any  `json:"posted"`
	}
	c.Do("POST", c.B("/assets/depreciation/run"), map[string]any{"through": "2026-03"}, &run)
	if run.Through != "2026-03" || run.Total != "300000" || len(run.Posted) != 3 {
		t.Fatalf("run %+v", run)
	}
	c.Do("POST", c.B("/assets/depreciation/run"), map[string]any{"through": "2026-03"}, &run)
	if len(run.Posted) != 0 {
		t.Fatal("run not idempotent")
	}
	if st, _ := c.Raw("POST", c.B("/assets/depreciation/run"), map[string]any{"through": "March"}); st < 400 {
		t.Fatal("bad month accepted")
	}

	var sched struct {
		Asset struct {
			BookValue string `json:"book_value"`
		} `json:"asset"`
		Commercial []struct {
			Month  string `json:"month"`
			Amount string `json:"amount"`
			Posted bool   `json:"posted"`
		} `json:"commercial"`
		Fiscal []map[string]any `json:"fiscal"`
	}
	c.Do("GET", c.B("/assets/"+asset.ID+"/schedule"), nil, &sched)
	if len(sched.Commercial) != 48 || !sched.Commercial[2].Posted || sched.Commercial[3].Posted || sched.Commercial[0].Month != "2026-01" {
		t.Fatalf("schedule %+v", sched.Commercial[:4])
	}
	if len(sched.Fiscal) != 48 || sched.Asset.BookValue != "4500000" {
		t.Fatalf("fiscal %d bv %s", len(sched.Fiscal), sched.Asset.BookValue)
	}

	// Financial edit refused while depreciation is posted.
	if st, body := c.Raw("PATCH", c.B("/assets/"+asset.ID), map[string]any{"cost": "5000000"}); st != http.StatusConflict {
		t.Fatalf("financial edit: %d %s", st, body)
	}
	c.Do("PATCH", c.B("/assets/"+asset.ID), map[string]any{"location": "Gudang"}, &asset)

	var reg struct {
		BookValue  string           `json:"book_value"`
		Categories []map[string]any `json:"categories"`
	}
	c.Do("GET", c.B("/assets/reports/register?as_of=2026-03-31"), nil, &reg)
	if reg.BookValue != "4500000" || len(reg.Categories) != 1 {
		t.Fatalf("register %+v", reg)
	}
	var fis struct {
		Rows []struct {
			Commercial string `json:"commercial"`
			Fiscal     string `json:"fiscal"`
		} `json:"rows"`
	}
	c.Do("GET", c.B("/assets/reports/fiscal?year=2026"), nil, &fis)
	if len(fis.Rows) != 1 || fis.Rows[0].Commercial != "300000" || fis.Rows[0].Fiscal != "1200000" {
		t.Fatalf("fiscal %+v", fis)
	}

	// Dispose, undo, reset.
	c.Do("POST", c.B("/assets/"+asset.ID+"/dispose"), map[string]any{"date": "2026-04-20", "type": "sale", "proceeds": "4000000", "account_id": bank}, &asset)
	if asset.Status != "disposed" {
		t.Fatalf("status %s", asset.Status)
	}
	c.Do("POST", c.B("/assets/"+asset.ID+"/undo-disposal"), nil, &asset)
	if asset.Status != "active" || asset.AccumDep != "400000" {
		t.Fatalf("after undo %+v", asset)
	}
	var reset struct {
		Reversed int `json:"reversed"`
	}
	c.Do("POST", c.B("/assets/"+asset.ID+"/reset-depreciation"), map[string]any{}, &reset)
	if reset.Reversed != 4 {
		t.Fatalf("reversed %d", reset.Reversed)
	}

	// Lock date refuses a run into the locked period.
	c.Do("PUT", c.B("/lock-date"), map[string]any{"lock_date": "2026-02-28"}, nil)
	st, body := c.Raw("POST", c.B("/assets/depreciation/run"), map[string]any{"through": "2026-03"})
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	if st != http.StatusConflict || e.Error.Code != "period_locked" {
		t.Fatalf("locked run: %d %s", st, body)
	}
}
