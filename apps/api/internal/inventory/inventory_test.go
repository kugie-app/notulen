package inventory_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

var day = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	biz  uuid.UUID
	wh   uuid.UUID
}

func setup(t *testing.T) *env {
	t.Helper()
	pool := testutil.DB(t)
	ctx, b := testutil.Business(t, pool)
	if err := inventory.Seed(ctx, pool, b.ID); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, ctx: ctx, biz: b.ID}
	wh, err := inventory.DefaultWarehouse(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	e.wh = wh
	return e
}

func (e *env) item(costing string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO items (business_id, code, name, costing_method) VALUES ($1, $2, $3, $4) RETURNING id`,
		e.biz, "I-"+uuid.NewString()[:8], "Barang "+costing, costing).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) warehouse(code string) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO warehouses (business_id, code, name) VALUES ($1, $2, $2) RETURNING id`, e.biz, code).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) tx(fn func(tx pgx.Tx) error) error { return dbx.WithTx(e.ctx, e.pool, fn) }

func src(t string) inventory.Source { return inventory.Source{SourceType: t, SourceID: uuid.New()} }

func (e *env) receive(item, wh uuid.UUID, qty, cost string, s inventory.Source) {
	e.t.Helper()
	if err := e.tx(func(tx pgx.Tx) error {
		return inventory.Receive(e.ctx, tx, inventory.ReceiveInput{ItemID: item, WarehouseID: wh, Date: day,
			Qty: money.MustParse(qty), UnitCost: money.MustParse(cost), Source: s})
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) issue(item, wh uuid.UUID, qty string, s inventory.Source) (money.D, error) {
	var cost money.D
	err := e.tx(func(tx pgx.Tx) (err error) {
		cost, err = inventory.Issue(e.ctx, tx, inventory.IssueInput{ItemID: item, WarehouseID: wh, Date: day, Qty: money.MustParse(qty), Source: s})
		return err
	})
	return cost, err
}

func (e *env) mustIssue(item, wh uuid.UUID, qty, want string) {
	e.t.Helper()
	cost, err := e.issue(item, wh, qty, src("sales_invoice"))
	if err != nil {
		e.t.Fatal(err)
	}
	if !cost.Equal(money.MustParse(want)) {
		e.t.Fatalf("issue %s: cost %s, want %s", qty, cost, want)
	}
}

func (e *env) onHand(item, wh uuid.UUID, wantQty, wantValue string) {
	e.t.Helper()
	q, v, err := inventory.OnHand(e.ctx, e.pool, item, wh)
	if err != nil {
		e.t.Fatal(err)
	}
	if !q.Equal(money.MustParse(wantQty)) || !v.Equal(money.MustParse(wantValue)) {
		e.t.Fatalf("on hand %s / %s, want %s / %s", q, v, wantQty, wantValue)
	}
}

func TestFIFOLayersAndPartialIssues(t *testing.T) {
	e := setup(t)
	it := e.item("fifo")
	e.receive(it, e.wh, "10", "100", src("goods_receipt"))
	e.receive(it, e.wh, "10", "120", src("goods_receipt"))
	e.receive(it, e.wh, "5", "150", src("goods_receipt"))
	e.mustIssue(it, e.wh, "5", "500")   // 5 × 100
	e.mustIssue(it, e.wh, "10", "1100") // 5 × 100 + 5 × 120
	e.mustIssue(it, e.wh, "7.5", "975") // 5 × 120 + 2.5 × 150
	e.onHand(it, e.wh, "2.5", "375")
	e.mustIssue(it, e.wh, "2.5", "375")
	e.onHand(it, e.wh, "0", "0")
}

func TestAverageCost(t *testing.T) {
	e := setup(t)
	it := e.item("average")
	e.receive(it, e.wh, "10", "100", src("goods_receipt"))
	e.receive(it, e.wh, "10", "130", src("goods_receipt"))
	e.mustIssue(it, e.wh, "4", "460") // avg 115
	e.onHand(it, e.wh, "16", "1840")
	e.receive(it, e.wh, "4", "160", src("goods_receipt")) // (1840 + 640) / 20 = 124
	e.mustIssue(it, e.wh, "5", "620")
	e.mustIssue(it, e.wh, "15", "1860") // empties the stock: the whole remaining value

	// Rounding: a third of 100 is 33.33; the last issue takes the remainder.
	it2 := e.item("average")
	e.receive(it2, e.wh, "3", "33.3333", src("goods_receipt"))
	e.onHand(it2, e.wh, "3", "100")
	e.mustIssue(it2, e.wh, "1", "33.33")
	e.mustIssue(it2, e.wh, "2", "66.67")
}

func TestReverseSourceRestoresLayers(t *testing.T) {
	e := setup(t)
	it := e.item("fifo")
	rcpt := src("goods_receipt")
	e.receive(it, e.wh, "10", "100", rcpt)
	e.receive(it, e.wh, "10", "120", src("goods_receipt"))
	sale := src("sales_invoice")
	if cost, err := e.issue(it, e.wh, "15", sale); err != nil || !cost.Equal(money.MustParse("1600")) {
		t.Fatalf("issue 15: %s %v", cost, err)
	}
	// The first receipt's layer was used: it can't be reversed yet.
	if err := e.tx(func(tx pgx.Tx) error { return inventory.ReverseSource(e.ctx, tx, rcpt.SourceType, rcpt.SourceID) }); !errors.Is(err, inventory.ErrStockUsed) {
		t.Fatalf("reverse used receipt: %v", err)
	}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.ReverseSource(e.ctx, tx, sale.SourceType, sale.SourceID) }); err != nil {
		t.Fatal(err)
	}
	e.onHand(it, e.wh, "20", "2200")
	// Layers are back: the next issue starts at 100 again.
	e.mustIssue(it, e.wh, "12", "1240")
	var moves int
	_ = e.pool.QueryRow(e.ctx, `SELECT count(*) FROM stock_moves WHERE source_id = $1`, sale.SourceID).Scan(&moves)
	if moves != 0 {
		t.Fatalf("reversed moves left: %d", moves)
	}
}

func TestInsufficientAndNegativeStock(t *testing.T) {
	e := setup(t)
	it := e.item("fifo")
	e.receive(it, e.wh, "2", "100", src("goods_receipt"))
	if _, err := e.issue(it, e.wh, "3", src("sales_invoice")); !errors.Is(err, inventory.ErrInsufficientStock) {
		t.Fatalf("want insufficient_stock, got %v", err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE inventory_settings SET allow_negative_stock = true WHERE business_id = $1`, e.biz); err != nil {
		t.Fatal(err)
	}
	e.mustIssue(it, e.wh, "3", "300") // 2 from the layer, 1 at the last cost
	e.onHand(it, e.wh, "-1", "-100")
	e.receive(it, e.wh, "5", "110", src("goods_receipt")) // fills the shortfall first
	// The receipt first absorbs the shortfall at the value it was issued at
	// (100), so the remaining 4 carry 550 − 100 = 450.
	e.mustIssue(it, e.wh, "4", "450")
	e.onHand(it, e.wh, "0", "0")
}

func trialBalanceZero(t *testing.T, e *env) {
	t.Helper()
	var d, c money.D
	if err := e.pool.QueryRow(e.ctx, `SELECT COALESCE(sum(debit),0), COALESCE(sum(credit),0) FROM journal_lines WHERE business_id = $1`, e.biz).Scan(&d, &c); err != nil {
		t.Fatal(err)
	}
	if !d.Equal(c) {
		t.Fatalf("trial balance: debit %s credit %s", d, c)
	}
}

func TestStockDocumentsPostToLedger(t *testing.T) {
	e := setup(t)
	inv := testutil.Account(t, e.pool, e.biz, "1-1300")
	transit := testutil.Account(t, e.pool, e.biz, "1-1301")
	adj := testutil.Account(t, e.pool, e.biz, "5-1300")
	it := e.item("average")
	wh2 := e.warehouse("CABANG")

	a := inventory.Adjustment{Date: datex.Of(day), WarehouseID: e.wh, Reason: "Saldo awal", Lines: []inventory.AdjustmentLine{
		{ItemID: it, Qty: money.MustParse("10"), UnitCost: money.MustParse("1000")}}}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.SaveAdjustment(e.ctx, tx, &a) }); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Balance(t, e.pool, e.biz, inv); got != "10000.00" {
		t.Fatalf("inventory after adjustment %s", got)
	}
	if got := testutil.Balance(t, e.pool, e.biz, adj); got != "-10000.00" {
		t.Fatalf("adjustment account %s", got)
	}

	// Edit the adjustment: 8 at 1000. Stock and ledger follow.
	a.Lines[0].Qty = money.MustParse("8")
	if err := e.tx(func(tx pgx.Tx) error { return inventory.SaveAdjustment(e.ctx, tx, &a) }); err != nil {
		t.Fatal(err)
	}
	e.onHand(it, e.wh, "8", "8000")
	if got := testutil.Balance(t, e.pool, e.biz, inv); got != "8000.00" {
		t.Fatalf("inventory after edit %s", got)
	}

	// Transfer 3 to the branch, in transit first.
	tr := inventory.Transfer{Date: datex.Of(day), FromWarehouseID: e.wh, ToWarehouseID: wh2, Lines: []inventory.TransferLine{{ItemID: it, Qty: money.MustParse("3")}}}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.CreateTransfer(e.ctx, tx, &tr, time.Time{}) }); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Balance(t, e.pool, e.biz, transit); got != "3000.00" {
		t.Fatalf("in transit %s", got)
	}
	if got := testutil.Balance(t, e.pool, e.biz, inv); got != "5000.00" {
		t.Fatalf("inventory while in transit %s", got)
	}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.ReceiveTransfer(e.ctx, tx, tr.ID, day.AddDate(0, 0, 2)) }); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Balance(t, e.pool, e.biz, transit); got != "0.00" {
		t.Fatalf("in transit after receipt %s", got)
	}
	if got := testutil.Balance(t, e.pool, e.biz, inv); got != "8000.00" {
		t.Fatalf("inventory after transfer %s", got)
	}
	e.onHand(it, e.wh, "5", "5000")
	e.onHand(it, wh2, "3", "3000")

	// Stock count in the main warehouse finds 4 (book 5): one lost.
	c := inventory.Count{Date: datex.Of(day.AddDate(0, 0, 3)), WarehouseID: e.wh, Lines: []inventory.CountLine{{ItemID: it, CountedQty: money.MustParse("4")}}}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.SaveCount(e.ctx, tx, &c) }); err != nil {
		t.Fatal(err)
	}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.PostCount(e.ctx, tx, c.ID) }); err != nil {
		t.Fatal(err)
	}
	got, err := inventory.GetCount(e.ctx, e.pool, c.ID)
	if err != nil || got.Status != "posted" || !got.Lines[0].BookQty.Equal(money.MustParse("5")) || !got.Lines[0].DiffQty.Equal(money.MustParse("-1")) {
		t.Fatalf("count %+v %v", got, err)
	}
	if got := testutil.Balance(t, e.pool, e.biz, inv); got != "7000.00" {
		t.Fatalf("inventory after count %s", got)
	}
	if got := testutil.Balance(t, e.pool, e.biz, adj); got != "-7000.00" {
		t.Fatalf("adjustment after count %s", got)
	}
	trialBalanceZero(t, e)

	// Voiding the transfer takes the goods back out of the branch.
	if err := e.tx(func(tx pgx.Tx) error { return inventory.VoidTransfer(e.ctx, tx, tr.ID) }); err != nil {
		t.Fatal(err)
	}
	e.onHand(it, e.wh, "7", "7000")
	e.onHand(it, wh2, "0", "0")
	if got := testutil.Balance(t, e.pool, e.biz, transit); got != "0.00" {
		t.Fatalf("in transit after void %s", got)
	}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.VoidCount(e.ctx, tx, c.ID) }); err != nil {
		t.Fatal(err)
	}
	if err := e.tx(func(tx pgx.Tx) error { return inventory.VoidAdjustment(e.ctx, tx, a.ID) }); err != nil {
		t.Fatal(err)
	}
	e.onHand(it, e.wh, "0", "0")
	if got := testutil.Balance(t, e.pool, e.biz, inv); got != "0.00" {
		t.Fatalf("inventory after voids %s", got)
	}
	trialBalanceZero(t, e)
}
