package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/jackc/pgx/v5"
)

var day = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func TestNormalize(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got := ledger.Normalize([]ledger.Line{
		{AccountID: a, Debit: money.MustParse("100.004")},
		{AccountID: b, Credit: money.MustParse("-50")}, // negative credit becomes a debit
		{AccountID: b, Debit: money.MustParse("10"), Credit: money.MustParse("10")},
		{AccountID: a, Debit: money.Zero},
	})
	if len(got) != 2 {
		t.Fatalf("want 2 lines, got %d", len(got))
	}
	if !got[0].Debit.Equal(money.MustParse("100")) || !got[1].Debit.Equal(money.MustParse("50")) {
		t.Fatalf("unexpected lines: %+v", got)
	}
}

func TestPostBalancedAndReverse(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	cash := testutil.Account(t, pool, biz.ID, "1-1001")
	capital := testutil.Account(t, pool, biz.ID, "3-1000")

	var id uuid.UUID
	err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) (err error) {
		id, err = ledger.Post(ctx, tx, ledger.Entry{Date: day, Memo: "setoran modal", Lines: []ledger.Line{
			ledger.Dr(cash, money.MustParse("10000000"), ""),
			ledger.Cr(capital, money.MustParse("10000000"), ""),
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.Balance(t, pool, biz.ID, cash); got != "10000000.00" {
		t.Fatalf("cash balance %s", got)
	}

	err = dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := ledger.Reverse(ctx, tx, id, day)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.Balance(t, pool, biz.ID, cash); got != "0.00" {
		t.Fatalf("cash after reversal %s", got)
	}
	// A second reversal is refused.
	err = dbx.WithTx(ctx, pool, func(tx pgx.Tx) error { _, err := ledger.Reverse(ctx, tx, id, day); return err })
	if err == nil {
		t.Fatal("expected already_reversed")
	}
}

func TestUnbalancedRejectedInGoAndInDB(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	cash := testutil.Account(t, pool, biz.ID, "1-1001")
	capital := testutil.Account(t, pool, biz.ID, "3-1000")

	err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, ledger.Entry{Date: day, Lines: []ledger.Line{
			ledger.Dr(cash, money.MustParse("100"), ""), ledger.Cr(capital, money.MustParse("99"), ""),
		}})
		return err
	})
	if !errors.Is(err, ledger.ErrUnbalanced) {
		t.Fatalf("want ErrUnbalanced, got %v", err)
	}

	// Bypass Go and write an unbalanced entry directly: the deferred trigger
	// rejects it at commit.
	err = dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var eid uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO journal_entries (business_id, number, date) VALUES ($1, 'X-1', $2) RETURNING id`, biz.ID, day).Scan(&eid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, business_id, line_no, account_id, debit) VALUES ($1, $2, 1, $3, 5)`, eid, biz.ID, cash)
		return err
	})
	if err == nil {
		t.Fatal("database accepted an unbalanced entry")
	}
}

func TestPostedLinesAreImmutable(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	cash := testutil.Account(t, pool, biz.ID, "1-1001")
	capital := testutil.Account(t, pool, biz.ID, "3-1000")
	err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, ledger.Entry{Date: day, Lines: []ledger.Line{
			ledger.Dr(cash, money.MustParse("1"), ""), ledger.Cr(capital, money.MustParse("1"), ""),
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE journal_lines SET debit = 2 WHERE business_id = $1 AND debit = 1`, biz.ID); err == nil {
		t.Fatal("update of a posted line was allowed")
	}
	if _, err := pool.Exec(context.Background(), `DELETE FROM journal_lines WHERE business_id = $1`, biz.ID); err == nil {
		t.Fatal("delete of a posted line was allowed")
	}
}

func TestRepostReplacesSourceEntries(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	ar := testutil.Account(t, pool, biz.ID, "1-1200")
	sales := testutil.Account(t, pool, biz.ID, "4-1000")
	src := uuid.New()
	post := func(amount string) {
		t.Helper()
		err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
			_, err := ledger.Repost(ctx, tx, ledger.Entry{Date: day, SourceType: "sales_invoice", SourceID: &src, Lines: []ledger.Line{
				ledger.Dr(ar, money.MustParse(amount), ""), ledger.Cr(sales, money.MustParse(amount), ""),
			}})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	post("1000")
	post("1500")
	post("1200")
	if got := testutil.Balance(t, pool, biz.ID, ar); got != "1200.00" {
		t.Fatalf("AR after reposts %s, want 1200.00", got)
	}
}

func TestMappedMarksUsed(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	id, err := ledger.Mapped(ctx, pool, "ppn_out")
	if err != nil {
		t.Fatal(err)
	}
	if id != testutil.Account(t, pool, biz.ID, "2-1300") {
		t.Fatal("ppn_out should map to 2-1300 PPN Keluaran")
	}
	var used bool
	_ = pool.QueryRow(context.Background(), `SELECT used_at IS NOT NULL FROM account_mappings WHERE business_id=$1 AND key='ppn_out'`, biz.ID).Scan(&used)
	if !used {
		t.Fatal("mapping not marked used")
	}
	if _, err := ledger.Mapped(ctx, pool, "no_such_key"); err == nil {
		t.Fatal("expected mapping_missing")
	}
}

func TestEveryMappingKeyIsSeeded(t *testing.T) {
	seeded := map[string]bool{}
	for _, a := range ledger.DefaultChart {
		for _, k := range a.Mapping {
			if seeded[k] {
				t.Errorf("mapping %s seeded twice", k)
			}
			seeded[k] = true
		}
	}
	for _, k := range ledger.MappingKeys {
		if !seeded[k.Key] {
			t.Errorf("mapping key %s has no default account", k.Key)
		}
	}
}

func TestCloseYearMovesProfitToRetainedEarnings(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	cash := testutil.Account(t, pool, biz.ID, "1-1001")
	sales := testutil.Account(t, pool, biz.ID, "4-1000")
	rent := testutil.Account(t, pool, biz.ID, "6-1001")
	re := testutil.Account(t, pool, biz.ID, "3-2000")
	d := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := ledger.Post(ctx, tx, ledger.Entry{Date: d, Lines: []ledger.Line{ledger.Dr(cash, money.MustParse("5000"), ""), ledger.Cr(sales, money.MustParse("5000"), "")}}); err != nil {
			return err
		}
		_, err := ledger.Post(ctx, tx, ledger.Entry{Date: d, Lines: []ledger.Line{ledger.Dr(rent, money.MustParse("1200"), ""), ledger.Cr(cash, money.MustParse("1200"), "")}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ye := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	if err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error { _, err := ledger.CloseYear(ctx, tx, ye); return err }); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Balance(t, pool, biz.ID, sales); got != "0.00" {
		t.Fatalf("sales after close %s", got)
	}
	if got := testutil.Balance(t, pool, biz.ID, re); got != "-3800.00" {
		t.Fatalf("retained earnings %s, want -3800.00 (credit)", got)
	}
	if err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error { _, err := ledger.CloseYear(ctx, tx, ye); return err }); err == nil {
		t.Fatal("closing the same year twice should fail")
	}
	var lock time.Time
	_ = pool.QueryRow(context.Background(), `SELECT lock_date FROM businesses WHERE id=$1`, biz.ID).Scan(&lock)
	if !lock.Equal(ye) {
		t.Fatalf("lock date %v", lock)
	}
}
