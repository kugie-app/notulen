package reports_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestReportEndpoints(t *testing.T) {
	c := apitest.New(t)
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	ids := map[string]string{}
	for _, a := range accts {
		ids[a.Code] = a.ID
	}
	journal := func(date string, lines ...[3]string) {
		var ls []map[string]string
		for _, l := range lines {
			ls = append(ls, map[string]string{"account_id": ids[l[0]], "debit": l[1], "credit": l[2]})
		}
		c.Do("POST", c.B("/journals"), map[string]any{"date": date, "lines": ls}, nil)
	}
	c.Do("PUT", c.B("/opening-balances"), map[string]any{"date": "2026-10-31", "lines": []map[string]string{
		{"account_id": ids["1-1101"], "debit": "10000000", "credit": "0"}}}, nil)
	journal("2026-11-05", [3]string{"1-1101", "3000000", "0"}, [3]string{"4-1001", "0", "3000000"})
	journal("2026-11-20", [3]string{"6-1001", "1200000", "0"}, [3]string{"1-1101", "0", "1200000"})

	var bs struct {
		Kind    string
		Columns []struct{ Label, Type string }
		Rows    []struct {
			Kind   string
			Values []any
		}
		Meta map[string]any
	}
	c.Do("GET", c.B("/reports/balance-sheet?as_of=2026-11-30&compare=previous_period"), nil, &bs)
	if bs.Kind != "balance_sheet" || bs.Meta["balanced"] != true || len(bs.Columns) != 3 {
		t.Fatalf("balance sheet: %+v", bs.Meta)
	}
	if got := bs.Meta["total_assets"].([]any)[0]; got != "11800000.00" {
		t.Fatalf("total assets %v", got)
	}
	var pl struct{ Meta map[string]any }
	c.Do("GET", c.B("/reports/profit-loss?from=2026-11-01&to=2026-11-30&lang=en"), nil, &pl)
	if got := pl.Meta["net_profit"].([]any)[0]; got != "1800000.00" {
		t.Fatalf("net profit %v", got)
	}

	for _, path := range []string{"/reports/balance-sheet?as_of=2026-11-30&format=xlsx", "/reports/profit-loss?from=2026-11-01&to=2026-11-30&format=xlsx"} {
		status, body := c.Raw("GET", c.B(path), nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", path, status, body)
		}
		f, err := excelize.OpenReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("%s: not xlsx: %v", path, err)
		}
		sheet := f.GetSheetName(0)
		if v, _ := f.GetCellValue(sheet, "A1"); v != "Usaha Uji" {
			t.Fatalf("%s: business cell %q", path, v)
		}
	}
	for _, p := range []string{"csv", "pdf"} {
		status, body := c.Raw("GET", c.B("/reports/trial-balance?from=2026-11-01&to=2026-11-30&format="+p), nil)
		if status != 200 || len(body) == 0 {
			t.Fatalf("trial balance %s: %d", p, status)
		}
	}
	for _, path := range []string{"/reports/cash-flow", "/reports/cash-summary", "/reports/general-ledger", "/reports/journal?source_type=manual", "/reports/equity-changes?year=2026", "/reports/executive-summary?as_of=2026-11-30"} {
		status, body := c.Raw("GET", c.B(path+sep(path)+"from=2026-11-01&to=2026-11-30"), nil)
		if status != 200 || !json.Valid(body) {
			t.Fatalf("%s: %d %s", path, status, body)
		}
	}
	if status, _ := c.Raw("GET", c.B("/reports/profit-loss?format=docx"), nil); status != 422 {
		t.Fatalf("bad format: %d", status)
	}
	if status, _ := c.Raw("GET", c.B("/reports/balance-sheet?as_of=31-12-2026"), nil); status != 422 {
		t.Fatalf("bad date: %d", status)
	}
}

func sep(p string) string {
	if bytes.ContainsRune([]byte(p), '?') {
		return "&"
	}
	return "?"
}
