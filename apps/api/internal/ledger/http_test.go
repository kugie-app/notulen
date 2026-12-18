package ledger_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestLedgerEndpoints(t *testing.T) {
	c := apitest.New(t)
	var accts []struct {
		ID, Code, Balance string
	}
	c.Do("GET", c.B("/accounts"), nil, &accts)
	ids := map[string]string{}
	for _, a := range accts {
		ids[a.Code] = a.ID
	}
	if len(accts) < 80 || ids["1-1001"] == "" {
		t.Fatalf("chart not seeded: %d accounts", len(accts))
	}
	// Unbalanced journal is rejected with a validation error.
	status, _ := c.Raw("POST", c.B("/journals"), map[string]any{"date": "2026-12-01", "lines": []map[string]string{
		{"account_id": ids["1-1001"], "debit": "100", "credit": "0"}, {"account_id": ids["3-1000"], "debit": "0", "credit": "90"}}})
	if status != 422 {
		t.Fatalf("unbalanced journal: status %d", status)
	}
	// Header accounts can't be posted to.
	status, _ = c.Raw("POST", c.B("/journals"), map[string]any{"date": "2026-12-01", "lines": []map[string]string{
		{"account_id": ids["1-1000"], "debit": "100", "credit": "0"}, {"account_id": ids["3-1000"], "debit": "0", "credit": "100"}}})
	if status != 422 {
		t.Fatalf("header account journal: status %d", status)
	}
	var created struct{ ID string }
	c.Do("POST", c.B("/journals"), map[string]any{"date": "2026-12-01", "memo": "modal", "lines": []map[string]string{
		{"account_id": ids["1-1001"], "debit": "100", "credit": "0"}, {"account_id": ids["3-1000"], "debit": "0", "credit": "100"}}}, &created)
	c.Do("POST", c.B("/journals/"+created.ID+"/reverse"), map[string]any{}, nil)

	// Opening balances: the difference goes to opening balance equity.
	var ob struct {
		Lines []struct {
			AccountCode string `json:"account_code"`
		} `json:"lines"`
	}
	c.Do("PUT", c.B("/opening-balances"), map[string]any{"date": "2026-11-30", "lines": []map[string]string{
		{"account_id": ids["1-1101"], "debit": "5000000", "credit": "0"}}}, &ob)
	if len(ob.Lines) != 2 || ob.Lines[1].AccountCode != "3-9000" {
		t.Fatalf("opening balance lines: %+v", ob.Lines)
	}
	// Lock the period; posting into it is refused.
	c.Do("PUT", c.B("/lock-date"), map[string]any{"lock_date": "2026-12-31"}, nil)
	status, _ = c.Raw("POST", c.B("/journals"), map[string]any{"date": "2026-12-01", "lines": []map[string]string{
		{"account_id": ids["1-1001"], "debit": "1", "credit": "0"}, {"account_id": ids["3-1000"], "debit": "0", "credit": "1"}}})
	if status != 409 {
		t.Fatalf("journal in locked period: status %d", status)
	}
}
