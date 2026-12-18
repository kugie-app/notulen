package actions_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/actions"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type actionRow struct {
	Key        string     `json:"key"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	Detail     string     `json:"detail"`
	Label      string     `json:"label"`
	Done       bool       `json:"done"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

func find(list []actionRow, kind string) *actionRow {
	for i := range list {
		if list[i].Kind == kind {
			return &list[i]
		}
	}
	return nil
}

func TestActionLanguageAndDoneHistory(t *testing.T) {
	c := apitest.New(t)
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	bank := ""
	for _, a := range accts {
		if a.Code == "1-1101" {
			bank = a.ID
		}
	}
	today := time.Now().UTC().Format("2006-01-02")
	var g struct{ ID string }
	c.Do("POST", c.B("/giros"), map[string]any{"giro_number": "BG-77", "amount": "1500000", "received_date": today, "due_date": today}, &g)

	var list []actionRow
	c.Do("GET", c.B("/actions"), nil, &list)
	giro := find(list, "giro_due")
	if giro == nil || giro.Title != "1 giro jatuh tempo" || giro.Label != "Cairkan" {
		t.Fatalf("default (business locale, id) %+v", list)
	}
	c.Do("GET", c.B("/actions?lang=en"), nil, &list)
	giro = find(list, "giro_due")
	if giro == nil || giro.Title != "1 giro due" || giro.Detail != "Total Rp 1,500,000" || giro.Label != "Clear" {
		t.Fatalf("english %+v", giro)
	}
	if m := find(list, "mappings_missing"); m != nil && m.Title == "" {
		t.Fatalf("english fallback %+v", m)
	}
	var done []actionRow
	c.Do("GET", c.B("/actions?status=done"), nil, &done)
	if len(done) != 0 {
		t.Fatalf("nothing done yet %+v", done)
	}

	// Snoozing hides the action but does not make it done.
	c.Do("POST", c.B("/actions/snooze"), map[string]any{"key": "giro_due", "until": "2099-01-01"}, nil)
	c.Do("GET", c.B("/actions"), nil, &list)
	if find(list, "giro_due") != nil {
		t.Fatal("snoozed action still listed")
	}
	c.Do("GET", c.B("/actions?status=done"), nil, &done)
	if len(done) != 0 {
		t.Fatalf("snoozed counted as done %+v", done)
	}

	// Clearing the giro resolves it: it moves to the done list, in both languages.
	c.Do("POST", c.B("/giros/"+g.ID+"/clear"), map[string]any{"date": today, "account_id": bank}, nil)
	c.Do("GET", c.B("/actions?all=true"), nil, &list)
	if find(list, "giro_due") != nil {
		t.Fatal("cleared giro still listed")
	}
	c.Do("GET", c.B("/actions?status=done"), nil, &done)
	d := find(done, "giro_due")
	if d == nil || !d.Done || d.ResolvedAt == nil || d.Title != "1 giro jatuh tempo" {
		t.Fatalf("done %+v", done)
	}
	c.Do("GET", c.B("/actions?status=done&lang=en"), nil, &done)
	if d := find(done, "giro_due"); d == nil || d.Title != "1 giro due" {
		t.Fatalf("done en %+v", done)
	}

	// After 7 days it is gone from the done list.
	actions.Now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	t.Cleanup(func() { actions.Now = time.Now })
	c.Do("GET", c.B("/actions?status=done"), nil, &done)
	if find(done, "giro_due") != nil {
		t.Fatalf("done older than 7 days %+v", done)
	}
	if st, _ := c.Raw("GET", c.B("/actions?status=nope"), nil); st != http.StatusUnprocessableEntity {
		t.Fatalf("bad status %d", st)
	}
}
