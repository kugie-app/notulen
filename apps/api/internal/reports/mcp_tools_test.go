package reports_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func TestMCPTools(t *testing.T) {
	b := setup(t)
	deps := &app.Deps{Pool: b.pool}
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	for _, n := range []string{"profit_loss", "balance_sheet", "cash_flow", "general_ledger"} {
		tl, ok := tools[n]
		if !ok {
			t.Fatalf("tool %s missing", n)
		}
		if tl.Module != tenancy.ModReports || tl.Action != tenancy.View || tl.Write {
			t.Fatalf("tool %s permission %s/%s write=%v", n, tl.Module, tl.Action, tl.Write)
		}
	}
	callErr := func(name string, args any) (*export.Report, error) {
		t.Helper()
		raw, _ := json.Marshal(args)
		out, err := tools[name].Call(b.ctx, deps, raw)
		if err != nil {
			return nil, err
		}
		return out.(*export.Report), nil
	}
	call := func(name string, args any) *export.Report {
		t.Helper()
		rep, err := callErr(name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return rep
	}

	// 2026 profit: 5,000,000 + 2,000,000 - 4,000,000 - 500,000.
	pl := call("profit_loss", map[string]any{"from": "2026-01-01", "to": "2026-12-31", "compare": "previous_year"})
	if pl.Kind != "profit_loss" || len(pl.Columns) != 3 {
		t.Fatalf("profit_loss: kind %s, %d columns", pl.Kind, len(pl.Columns))
	}
	eq(t, "net profit 2026", metaStr(t, pl, "net_profit", 0), d("2500000"))
	eq(t, "net profit 2025 (closed year still shows)", metaStr(t, pl, "net_profit", 1), d("75000"))
	monthly := call("profit_loss", map[string]any{"from": "2026-01-01", "to": "2026-06-30", "columns": "monthly", "lang": "en"})
	if len(monthly.Columns) != 7 || monthly.Lang != "en" {
		t.Fatalf("monthly profit_loss: %d columns, lang %s", len(monthly.Columns), monthly.Lang)
	}
	eq(t, "may expense", metaStr(t, monthly, "net_profit", 4), d("-4000000"))

	bs := call("balance_sheet", map[string]any{"as_of": "2026-12-31", "compare": "previous_period", "compare_count": 2})
	if bs.Meta["balanced"] != true || len(bs.Columns) != 4 {
		t.Fatalf("balance_sheet: balanced %v, %d columns", bs.Meta["balanced"], len(bs.Columns))
	}
	for i := 0; i < 3; i++ {
		eq(t, "assets = liabilities + equity", metaStr(t, bs, "total_assets", i), metaStr(t, bs, "total_liabilities_equity", i))
	}
	eq(t, "current year profit", metaStr(t, bs, "current_year_profit", 0), d("2500000"))

	cf := call("cash_flow", map[string]any{"from": "2026-01-01", "to": "2026-12-31"})
	if cf.Kind != "cash_flow" || cf.Meta["reconciles"] != true {
		t.Fatalf("cash_flow: kind %s reconciles %v", cf.Kind, cf.Meta["reconciles"])
	}
	if _, err := callErr("cash_flow", nil); err != nil {
		t.Fatalf("cash_flow defaults: %v", err)
	}

	gl := call("general_ledger", map[string]any{"from": "2026-01-01", "to": "2026-12-31", "account_codes": []string{"1-1001"}})
	if gl.Kind != "general_ledger" {
		t.Fatalf("general_ledger kind %s", gl.Kind)
	}
	b2, _ := json.Marshal(gl.Meta["accounts"])
	var accts []struct{ Closing string }
	if err := json.Unmarshal(b2, &accts); err != nil || len(accts) != 1 {
		t.Fatalf("general_ledger accounts %s (%v)", b2, err)
	}
	// Petty cash: 2,000,000 in, 1,000,000 out.
	eq(t, "petty cash closing", d(accts[0].Closing), d("1000000"))
	if _, err := callErr("general_ledger", map[string]any{"from": "2026-01-01", "to": "2026-12-31"}); err != nil {
		t.Fatalf("general_ledger unfiltered: %v", err)
	}

	// Errors an agent can read.
	for _, c := range []struct {
		tool  string
		args  map[string]any
		field string
	}{
		{"profit_loss", map[string]any{"from": "2026-13-01"}, "from"},
		{"profit_loss", map[string]any{"from": "2026-06-01", "to": "2026-05-01"}, "to"},
		{"profit_loss", map[string]any{"columns": "monthly", "compare": "previous_year"}, "columns"},
		{"balance_sheet", map[string]any{"compare": "previous_period", "compare_count": 13}, "compare_count"},
		{"balance_sheet", map[string]any{"as_of": "2026-01-31", "from": "2026-02-01", "columns": "monthly"}, "from"},
		{"general_ledger", map[string]any{"account_codes": []string{"9-9999"}}, "account_codes"},
	} {
		_, err := callErr(c.tool, c.args)
		var he *httpjson.Error
		if !errors.As(err, &he) {
			t.Fatalf("%s %v: want httpjson error, got %v", c.tool, c.args, err)
		}
		if _, ok := he.Fields[c.field]; !ok {
			t.Fatalf("%s %v: want field %s, got %+v", c.tool, c.args, c.field, he)
		}
	}
}
