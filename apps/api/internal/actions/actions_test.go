package actions_test

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/actions"
	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/assets"
	"github.com/kugie-app/notulen/apps/api/internal/banking"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	_ "github.com/kugie-app/notulen/apps/api/internal/modules"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestActionCenter(t *testing.T) {
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	actions.Now = func() time.Time { return time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { actions.Now = time.Now })
	tx := func(fn func(tx pgx.Tx) error) {
		t.Helper()
		if err := dbx.WithTx(ctx, pool, fn); err != nil {
			t.Fatal(err)
		}
	}
	acct := func(code string) uuid.UUID { return testutil.Account(t, pool, b.ID, code) }

	// An asset bought in September with nothing posted: depreciation is due.
	if err := assets.SeedCategories(ctx, pool, b.ID); err != nil {
		t.Fatal(err)
	}
	cats, _ := sqlc.New(pool).ListAssetCategories(ctx, b.ID)
	name, cost := "Laptop", dec("12000000")
	acq, _ := datex.Parse("2026-09-10")
	tx(func(tx pgx.Tx) error {
		_, err := assets.CreateAsset(ctx, tx, assets.AssetInput{Name: &name, CategoryID: &cats[0].ID, AcquisitionDate: &acq, Cost: &cost})
		return err
	})
	// A customer owing since October (30 days default terms).
	var cust uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO contacts (business_id, code, name, is_customer) VALUES ($1, 'C-9', 'PT Lambat Bayar', true) RETURNING id`, b.ID).Scan(&cust); err != nil {
		t.Fatal(err)
	}
	tx(func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, ledger.Entry{Date: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Lines: []ledger.Line{
			ledger.Dr(acct("1-1200"), dec("2500000"), "Piutang").WithContact(&cust), ledger.Cr(acct("4-1000"), dec("2500000"), "Penjualan")}})
		return err
	})
	// Unmatched statement lines.
	data, err := os.ReadFile("../banking/statement/testdata/bri.csv")
	if err != nil {
		t.Fatal(err)
	}
	tx(func(tx pgx.Tx) error {
		_, err := banking.Import(ctx, tx, banking.ImportInput{AccountID: acct("1-1101"), FileName: "bri.csv", Data: data})
		return err
	})

	list, err := actions.List(ctx, pool, false)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]actions.View{}
	for _, a := range list {
		keys[a.Kind] = a
	}
	unmatched, ok := keys["bank_unmatched"]
	if !ok || unmatched.Count != 3 {
		t.Fatalf("bank_unmatched missing: %+v", list)
	}
	dep, ok := keys["depreciation_due"]
	if !ok || dep.Key != "depreciation_due:2026-11" || dep.Count != 1 {
		t.Fatalf("depreciation_due missing: %+v", list)
	}
	// The registered receivables_overdue source is document-based (package
	// actionsources); the ledger fallback still ages raw journal receivables.
	ar, err := actions.LedgerOverdue(ctx, pool, true, actions.Today())
	if err != nil || len(ar) != 1 || !ar[0].Amount.Equal(dec("2500000")) {
		t.Fatalf("ledger receivables overdue: %+v %v", ar, err)
	}
	if _, ok := keys["close_month"]; !ok {
		t.Fatalf("close_month missing: %+v", list)
	}
	if list[0].Priority > list[len(list)-1].Priority {
		t.Fatal("not sorted by priority")
	}

	// Snooze hides until the date; dismiss hides for good; restore brings it back.
	tx(func(tx pgx.Tx) error {
		_, err := actions.Snooze(ctx, tx, unmatched.Key, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
		return err
	})
	tx(func(tx pgx.Tx) error { _, err := actions.Dismiss(ctx, tx, dep.Key); return err })
	list, _ = actions.List(ctx, pool, false)
	for _, a := range list {
		if a.Key == unmatched.Key || a.Key == dep.Key {
			t.Fatalf("%s should be hidden", a.Key)
		}
	}
	all, _ := actions.List(ctx, pool, true)
	if len(all) != len(list)+2 {
		t.Fatalf("all %d visible %d", len(all), len(list))
	}
	// On the snooze date it shows again.
	actions.Now = func() time.Time { return time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC) }
	list, _ = actions.List(ctx, pool, false)
	found := false
	for _, a := range list {
		found = found || a.Key == unmatched.Key
	}
	if !found {
		t.Fatal("snooze should end on its date")
	}
	tx(func(tx pgx.Tx) error { return actions.Restore(ctx, tx, dep.Key) })
	list, _ = actions.List(ctx, pool, false)
	found = false
	for _, a := range list {
		found = found || a.Key == dep.Key
	}
	if !found {
		t.Fatal("restore")
	}
	// MCP get_actions.
	for _, tool := range app.MCPTools() {
		if tool.Name == "get_actions" {
			out, err := tool.Call(ctx, &app.Deps{Pool: pool}, nil)
			if err != nil || len(out.(map[string]any)["actions"].([]actions.View)) == 0 {
				t.Fatalf("get_actions %v %v", out, err)
			}
		}
	}
	// Snoozing into the past is refused.
	if err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := actions.Snooze(ctx, tx, "x", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
		return err
	}); err == nil {
		t.Fatal("past snooze accepted")
	}
}

func TestLedgerOverdueFIFO(t *testing.T) {
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	var c uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO contacts (business_id, code, name, is_customer, payment_terms_days) VALUES ($1, 'C-1', 'A', true, 10) RETURNING id`, b.ID).Scan(&c); err != nil {
		t.Fatal(err)
	}
	ar, rev, bank := testutil.Account(t, pool, b.ID, "1-1200"), testutil.Account(t, pool, b.ID, "4-1000"), testutil.Account(t, pool, b.ID, "1-1101")
	post := func(date string, lines ...ledger.Line) {
		d, _ := time.Parse("2006-01-02", date)
		if err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error { _, err := ledger.Post(ctx, tx, ledger.Entry{Date: d, Lines: lines}); return err }); err != nil {
			t.Fatal(err)
		}
	}
	post("2026-11-01", ledger.Dr(ar, dec("100"), "").WithContact(&c), ledger.Cr(rev, dec("100"), ""))
	post("2026-12-10", ledger.Dr(ar, dec("300"), "").WithContact(&c), ledger.Cr(rev, dec("300"), ""))
	post("2026-12-11", ledger.Dr(bank, dec("150"), ""), ledger.Cr(ar, dec("150"), "").WithContact(&c))
	// Payment 150 settles the 100 from November and 50 of the 300 (due 20 Dec).
	got, err := actions.LedgerOverdue(ctx, pool, true, time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC))
	if err != nil || len(got) != 0 {
		t.Fatalf("nothing overdue yet: %+v %v", got, err)
	}
	got, _ = actions.LedgerOverdue(ctx, pool, true, time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC))
	if len(got) != 1 || !got[0].Amount.Equal(dec("250")) || got[0].Oldest.Format("2006-01-02") != "2026-12-20" {
		t.Fatalf("overdue %+v", got)
	}
}
