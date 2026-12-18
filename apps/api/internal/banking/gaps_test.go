package banking_test

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestImportDryRunPagingNamesAndDaysApart(t *testing.T) {
	c := apitest.New(t)
	a := accounts(t, c)
	bank := a["1-1101"]
	var cust struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Angin Segar", "is_customer": true}, &cust)
	// A receipt a day before the statement line, so a match is suggested.
	c.Do("POST", c.B("/bank-transactions"), map[string]any{"kind": "receive", "date": "2026-12-01", "account_id": bank, "contact_id": cust.ID,
		"lines": []map[string]any{{"account_id": a["1-1200"], "amount": "2250000"}}}, nil)

	data, err := os.ReadFile("statement/testdata/bri.csv")
	if err != nil {
		t.Fatal(err)
	}
	type preview struct {
		DryRun     bool   `json:"dry_run"`
		Format     string `json:"format"`
		RowsRead   int    `json:"rows_read"`
		New        int    `json:"new"`
		Duplicates int    `json:"duplicates"`
		Lines      []struct {
			Row       int    `json:"row"`
			Date      string `json:"date"`
			Amount    string `json:"amount"`
			Duplicate bool   `json:"duplicate"`
		} `json:"lines"`
	}
	st, body := c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports?dry_run=1"), "file", "bri.csv", data, nil)
	if st != http.StatusOK {
		t.Fatalf("dry run %d %s", st, body)
	}
	var p preview
	_ = json.Unmarshal(body, &p)
	if !p.DryRun || p.Format != "bri" || p.RowsRead != 3 || p.New != 3 || p.Duplicates != 0 || len(p.Lines) != 3 || p.Lines[0].Date != "2026-12-02" || p.Lines[0].Amount != "2250000" {
		t.Fatalf("preview %+v", p)
	}
	var paged struct {
		Items []line `json:"items"`
		Total int    `json:"total"`
	}
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines?paged=1"), nil, &paged)
	if paged.Total != 0 || len(paged.Items) != 0 {
		t.Fatalf("dry run saved lines %+v", paged)
	}
	// Commit, then the preview flags every line as a duplicate.
	if st, body := c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports"), "file", "bri.csv", data, nil); st != http.StatusCreated {
		t.Fatalf("import %d %s", st, body)
	}
	_, body = c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports?dry_run=true"), "file", "bri.csv", data, nil)
	_ = json.Unmarshal(body, &p)
	if p.Duplicates != 3 || p.New != 0 || !p.Lines[2].Duplicate {
		t.Fatalf("preview after import %+v", p)
	}
	if st, _ := c.Upload(c.B("/bank-accounts/"+bank+"/statement-imports?dry_run=1"), "file", "x.csv", []byte("a,b\n1,2\n"), nil); st != http.StatusUnprocessableEntity {
		t.Fatalf("garbage preview %d", st)
	}

	// Paging: the plain array stays the default.
	var all []line
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines"), nil, &all)
	if len(all) != 3 {
		t.Fatalf("lines %d", len(all))
	}
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines?paged=1&limit=2&offset=2"), nil, &paged)
	if paged.Total != 3 || len(paged.Items) != 1 || paged.Items[0].ID != all[2].ID {
		t.Fatalf("page %+v", paged)
	}
	var desc []line
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines?order=desc&limit=1"), nil, &desc)
	if len(desc) != 1 || desc[0].ID != all[2].ID {
		t.Fatalf("newest first %+v", desc)
	}
	var withDays struct {
		Items []struct {
			Suggestions []struct {
				Kind      string `json:"kind"`
				DaysApart *int   `json:"days_apart"`
			} `json:"suggestions"`
		} `json:"items"`
		Total int `json:"total"`
	}
	c.Do("GET", c.B("/bank-accounts/"+bank+"/statement-lines?paged=1&status=unmatched&limit=1"), nil, &withDays)
	if withDays.Total != 3 || len(withDays.Items[0].Suggestions) == 0 || withDays.Items[0].Suggestions[0].DaysApart == nil || *withDays.Items[0].Suggestions[0].DaysApart != 1 {
		t.Fatalf("suggestion days %+v", withDays)
	}

	// Names on giros, transactions and rules.
	c.Do("POST", c.B("/giros"), map[string]any{"giro_number": "BG-9", "contact_id": cust.ID, "amount": "1000", "received_date": "2026-12-01"}, nil)
	var giros []struct {
		ContactName        string `json:"contact_name"`
		CounterAccountName string `json:"counter_account_name"`
		CounterAccountCode string `json:"counter_account_code"`
	}
	c.Do("GET", c.B("/giros"), nil, &giros)
	if len(giros) != 1 || giros[0].ContactName != "PT Angin Segar" || giros[0].CounterAccountName == "" || giros[0].CounterAccountCode == "" {
		t.Fatalf("giros %+v", giros)
	}
	var txs []struct {
		ContactName string `json:"contact_name"`
		AccountCode string `json:"account_code"`
		AccountName string `json:"account_name"`
	}
	c.Do("GET", c.B("/bank-transactions?from=2026-12-01&to=2026-12-31"), nil, &txs)
	if len(txs) != 1 || txs[0].ContactName != "PT Angin Segar" || txs[0].AccountCode != "1-1101" || txs[0].AccountName == "" {
		t.Fatalf("transactions %+v", txs)
	}
	c.Do("POST", c.B("/bank-rules"), map[string]any{"contains": "ADMIN", "target_account_id": a["8-1000"], "bank_account_id": bank}, nil)
	var rules []struct {
		BankAccountCode   string `json:"bank_account_code"`
		TargetAccountCode string `json:"target_account_code"`
		TargetAccountName string `json:"target_account_name"`
		ContactName       string `json:"contact_name"`
	}
	c.Do("GET", c.B("/bank-rules"), nil, &rules)
	if len(rules) != 1 || rules[0].BankAccountCode != "1-1101" || rules[0].TargetAccountCode != "8-1000" || rules[0].TargetAccountName == "" || rules[0].ContactName != "" {
		t.Fatalf("rules %+v", rules)
	}
}
