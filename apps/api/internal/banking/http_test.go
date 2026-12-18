package banking_test

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func accounts(t *testing.T, c *apitest.Client) map[string]string {
	var accts []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	c.Do("GET", c.B("/accounts"), nil, &accts)
	out := map[string]string{}
	for _, a := range accts {
		out[a.Code] = a.ID
	}
	return out
}

type line struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
	Suggestions []struct {
		Kind      string `json:"kind"`
		Candidate *struct {
			JournalLineID string `json:"journal_line_id"`
		} `json:"candidate"`
	} `json:"suggestions"`
}

func TestBankingEndpoints(t *testing.T) {
	c := apitest.New(t)
	a := accounts(t, c)
	bank, cash := a["1-1101"], a["1-1001"]

	// Transfers.
	var tr struct {
		ID     string `json:"id"`
		Number string `json:"number"`
	}
	c.Do("POST", c.B("/bank-transfers"), map[string]any{"date": "2026-12-01", "from_account_id": bank, "to_account_id": cash, "amount": "500000", "fee": "2500"}, &tr)
	if tr.Number != "TRF/2026/12/0001" {
		t.Fatalf("transfer %+v", tr)
	}
	c.Do("PUT", c.B("/bank-transfers/"+tr.ID), map[string]any{"date": "2026-12-01", "from_account_id": bank, "to_account_id": cash, "amount": "400000"}, nil)
	c.Do("GET", c.B("/bank-transfers/"+tr.ID), nil, nil)
	var trs []map[string]any
	c.Do("GET", c.B("/bank-transfers?from=2026-12-01&to=2026-12-31"), nil, &trs)
	if len(trs) != 1 {
		t.Fatalf("transfers %d", len(trs))
	}
	c.Do("POST", c.B("/bank-transfers/"+tr.ID+"/void"), nil, nil)
	if st, body := c.Raw("POST", c.B("/bank-transfers"), map[string]any{"date": "2026-12-01", "from_account_id": bank, "to_account_id": bank, "amount": "1"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("same account %d %s", st, body)
	}

	// Receive and spend.
	var rcv struct {
		ID     string `json:"id"`
		Number string `json:"number"`
	}
	c.Do("POST", c.B("/bank-transactions"), map[string]any{"kind": "receive", "date": "2026-12-02", "account_id": bank,
		"lines": []map[string]any{{"account_id": a["1-1200"], "amount": "2250000", "description": "Pelunasan"}}}, &rcv)
	c.Do("PUT", c.B("/bank-transactions/"+rcv.ID), map[string]any{"kind": "receive", "date": "2026-12-02", "account_id": bank,
		"lines": []map[string]any{{"account_id": a["1-1200"], "amount": "2250000"}}}, nil)
	c.Do("GET", c.B("/bank-transactions/"+rcv.ID), nil, nil)
	var spend struct {
		ID string `json:"id"`
	}
	c.Do("POST", c.B("/bank-transactions"), map[string]any{"kind": "spend", "date": "2026-12-03", "account_id": bank,
		"lines": []map[string]any{{"account_id": a["6-1005"], "amount": "1000"}}}, &spend)
	c.Do("POST", c.B("/bank-transactions/"+spend.ID+"/void"), nil, nil)
	var txs []map[string]any
	c.Do("GET", c.B("/bank-transactions?kind=receive&from=2026-12-01&to=2026-12-31"), nil, &txs)
	if len(txs) != 1 {
		t.Fatalf("transactions %d", len(txs))
	}

	// Giro register.
	var g struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	c.Do("POST", c.B("/giros"), map[string]any{"giro_number": "BG-1", "amount": "1000000", "received_date": "2026-12-01", "due_date": "2026-12-10"}, &g)
	c.Do("POST", c.B("/giros/"+g.ID+"/clear"), map[string]any{"date": "2026-12-10", "account_id": bank}, &g)
	if g.Status != "cleared" {
		t.Fatalf("giro %+v", g)
	}
	c.Do("POST", c.B("/giros/"+g.ID+"/unclear"), nil, &g)
	c.Do("POST", c.B("/giros/"+g.ID+"/bounce"), nil, &g)
	var g2 struct{ ID string }
	c.Do("POST", c.B("/giros"), map[string]any{"giro_number": "BG-2", "amount": "5", "received_date": "2026-12-01"}, &g2)
	c.Do("POST", c.B("/giros/"+g2.ID+"/void"), nil, nil)
	var giros []map[string]any
	c.Do("GET", c.B("/giros?status=bounced"), nil, &giros)
	if len(giros) != 1 {
		t.Fatalf("giros %d", len(giros))
	}

	// Statement import (multipart) and dedupe.
	data, err := os.ReadFile("statement/testdata/bri.csv")
	if err != nil {
		t.Fatal(err)
	}
	st, body := c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports"), "file", "bri.csv", data, map[string]string{"format": "auto"})
	if st != http.StatusCreated {
		t.Fatalf("import %d %s", st, body)
	}
	var imp struct {
		Format        string `json:"format"`
		RowsImported  int    `json:"rows_imported"`
		RowsDuplicate int    `json:"rows_duplicate"`
	}
	_ = json.Unmarshal(body, &imp)
	if imp.Format != "bri" || imp.RowsImported != 3 {
		t.Fatalf("import %+v", imp)
	}
	_, body = c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports"), "file", "bri.csv", data, nil)
	_ = json.Unmarshal(body, &imp)
	if imp.RowsImported != 0 || imp.RowsDuplicate != 3 {
		t.Fatalf("re-import %+v", imp)
	}
	mapping := `{"date":"Tgl","description":"Keterangan","amount":"Mutasi","balance":"Saldo","date_format":"DD-MM-YYYY","decimal_sep":","}`
	gen, _ := os.ReadFile("statement/testdata/generic_id.csv")
	if st, body := c.Upload(c.B("/bank-accounts/"+cash+"/statement-imports"), "file", "kas.csv", gen, map[string]string{"mapping": mapping}); st != http.StatusCreated {
		t.Fatalf("custom import %d %s", st, body)
	}
	if st, _ := c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports"), "file", "x.csv", []byte("a,b\n1,2\n"), nil); st != http.StatusUnprocessableEntity {
		t.Fatalf("garbage import %d", st)
	}
	c.Do("GET", c.B("/statement-formats"), nil, nil)

	var lines []line
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines?status=unmatched"), nil, &lines)
	if len(lines) != 3 || lines[0].Amount != "2250000" {
		t.Fatalf("lines %+v", lines)
	}
	// The receipt matches the first line.
	if len(lines[0].Suggestions) == 0 || lines[0].Suggestions[0].Candidate == nil {
		t.Fatalf("no suggestion %+v", lines[0])
	}
	c.Do("GET", c.B("/bank-statement-lines/"+lines[0].ID+"/suggestions"), nil, nil)
	var book []map[string]any
	c.Do("GET", c.B("/bank-accounts/"+bank+"/book-lines"), nil, &book)
	c.Do("POST", c.B("/bank-statement-lines/match"), map[string]any{"statement_line_ids": []string{lines[0].ID},
		"journal_line_ids": []string{lines[0].Suggestions[0].Candidate.JournalLineID}}, nil)

	// Rule + create from statement.
	var rule struct{ ID string }
	c.Do("POST", c.B("/bank-rules"), map[string]any{"contains": "BIAYA ADMIN", "target_account_id": a["8-1000"], "direction": "out"}, &rule)
	c.Do("PUT", c.B("/bank-rules/"+rule.ID), map[string]any{"contains": "BIAYA ADMIN", "target_account_id": a["8-1000"]}, nil)
	var rules []map[string]any
	c.Do("GET", c.B("/bank-rules"), nil, &rules)
	c.Do("POST", c.B("/bank-statement-lines/"+lines[2].ID+"/create"), map[string]any{"rule_id": rule.ID}, nil)
	c.Do("POST", c.B("/bank-statement-lines/"+lines[1].ID+"/create"), map[string]any{"account_id": a["6-1002"], "description": "Listrik"}, nil)
	c.Do("POST", c.B("/bank-statement-lines/"+lines[1].ID+"/unmatch"), nil, nil)
	c.Do("POST", c.B("/bank-statement-lines/"+lines[1].ID+"/ignore"), nil, nil)
	c.Do("POST", c.B("/bank-statement-lines/"+lines[1].ID+"/unignore"), nil, nil)
	c.Do("DELETE", c.B("/bank-rules/"+rule.ID), nil, nil)

	var summary []struct {
		Code      string `json:"code"`
		Unmatched int    `json:"unmatched"`
	}
	c.Do("GET", c.B("/bank-accounts"), nil, &summary)
	for _, s := range summary {
		if s.Code == "1-1101" && s.Unmatched != 1 {
			t.Fatalf("summary %+v", s)
		}
	}

	// Reconciliation session.
	var rec struct {
		ID         string `json:"id"`
		Difference string `json:"difference"`
		Status     string `json:"status"`
		Lines      []struct {
			JournalLineID string `json:"journal_line_id"`
			Cleared       bool   `json:"cleared"`
		} `json:"lines"`
	}
	c.Do("POST", c.B("/bank-reconciliations"), map[string]any{"account_id": bank, "statement_end_date": "2026-12-31", "statement_end_balance": "2237500"}, &rec)
	c.Do("GET", c.B("/bank-reconciliations/"+rec.ID), nil, &rec)
	c.Do("PATCH", c.B("/bank-reconciliations/"+rec.ID), map[string]any{"statement_end_balance": "2237500"}, &rec)
	if rec.Difference != "0" {
		t.Fatalf("difference %s", rec.Difference)
	}
	c.Do("GET", c.B("/bank-reconciliations/"+rec.ID+"/report?format=csv"), nil, nil)
	c.Do("POST", c.B("/bank-reconciliations/"+rec.ID+"/complete"), nil, &rec)
	if rec.Status != "completed" {
		t.Fatalf("rec %+v", rec)
	}
	var recs []map[string]any
	c.Do("GET", c.B("/bank-reconciliations?account_id="+bank), nil, &recs)
	if st, _ := c.Raw("POST", c.B("/bank-statement-lines/"+lines[0].ID+"/unmatch"), nil); st != http.StatusConflict {
		t.Fatalf("unmatch reconciled %d", st)
	}
	c.Do("DELETE", c.B("/bank-reconciliations/"+rec.ID), nil, nil)
	c.Do("POST", c.B("/bank-statement-lines/"+lines[0].ID+"/unmatch"), nil, nil)

	// Account statement report.
	var rep struct {
		Rows []struct {
			Values []any `json:"values"`
		} `json:"rows"`
	}
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-report?from=2026-12-01&to=2026-12-31"), nil, &rep)
	if len(rep.Rows) < 3 {
		t.Fatalf("statement report %+v", rep)
	}
	if st, _ := c.Raw("GET", c.B("/bank-accounts/"+bank+"/statement-report?format=xlsx"), nil); st != http.StatusOK {
		t.Fatalf("xlsx %d", st)
	}
}
