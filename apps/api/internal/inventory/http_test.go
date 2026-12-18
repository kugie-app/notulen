package inventory_test

import (
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestItemsAndStockEndpoints(t *testing.T) {
	c := apitest.New(t)

	var units []struct{ ID, Code string }
	c.Do("GET", c.B("/units"), nil, &units)
	unit := map[string]string{}
	for _, u := range units {
		unit[u.Code] = u.ID
	}
	if unit["PCS"] == "" || unit["BOX"] == "" {
		t.Fatalf("units not seeded: %+v", units)
	}
	var whs []struct {
		ID, Name  string
		IsDefault bool `json:"is_default"`
	}
	c.Do("GET", c.B("/warehouses"), nil, &whs)
	if len(whs) != 1 || whs[0].Name != "Gudang Utama" || !whs[0].IsDefault {
		t.Fatalf("warehouses: %+v", whs)
	}
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	var ppn string
	for _, x := range taxes {
		if x.Code == "PPN12" {
			ppn = x.ID
		}
	}

	var cat struct{ ID string }
	c.Do("POST", c.B("/item-categories"), map[string]any{"name": "Minuman"}, &cat)
	type item struct {
		ID, Code, Type string
		TrackStock     bool   `json:"track_stock"`
		CoretaxCode    string `json:"coretax_code"`
		CoretaxKind    string `json:"coretax_kind"`
		Units          []struct {
			UnitCode string `json:"unit_code"`
			Factor   string
		}
	}
	var kopi item
	c.Do("POST", c.B("/items"), map[string]any{
		"name": "Kopi Bubuk 250g", "category_id": cat.ID, "unit_id": unit["PCS"], "sell_price": "45000", "buy_price": "30000",
		"sales_tax_id": ppn, "coretax_code": "000000", "costing_method": "fifo", "min_stock": "20",
		"units": []map[string]any{{"unit_id": unit["BOX"], "factor": "12"}},
	}, &kopi)
	if kopi.Code != "ITEM-0001" || !kopi.TrackStock || kopi.CoretaxKind != "goods" || len(kopi.Units) != 1 || kopi.Units[0].Factor != "12" {
		t.Fatalf("item: %+v", kopi)
	}
	var svc item
	c.Do("POST", c.B("/items"), map[string]any{"name": "Jasa Instalasi", "type": "service"}, &svc)
	if svc.TrackStock || svc.CoretaxKind != "service" {
		t.Fatalf("service: %+v", svc)
	}
	if st, _ := c.Raw("POST", c.B("/items"), map[string]any{"name": "X", "coretax_code": "12"}); st != 422 {
		t.Fatalf("bad coretax code: %d", st)
	}

	// Stock adjustment in: 24 at 30.000.
	var adj struct {
		ID, Number, Status string
		Lines              []struct {
			TotalCost string `json:"total_cost"`
		}
	}
	c.Do("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-12-01", "warehouse_id": whs[0].ID, "reason": "Saldo awal",
		"lines": []map[string]any{{"item_id": kopi.ID, "qty": "24", "unit_cost": "30000"}}}, &adj)
	if adj.Status != "posted" || adj.Lines[0].TotalCost != "720000" || adj.Number == "" {
		t.Fatalf("adjustment: %+v", adj)
	}
	// Out more than on hand is refused.
	if st, body := c.Raw("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-12-02", "warehouse_id": whs[0].ID, "reason": "Rusak",
		"lines": []map[string]any{{"item_id": kopi.ID, "qty": "-30"}}}); st != 409 {
		t.Fatalf("insufficient: %d %s", st, body)
	}
	c.Do("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-12-02", "warehouse_id": whs[0].ID, "reason": "Rusak",
		"lines": []map[string]any{{"item_id": kopi.ID, "qty": "-6"}}}, nil)

	var stock struct {
		Rows []struct {
			Qty, Value string
			AvgCost    string `json:"avg_cost"`
		}
		TotalValue string `json:"total_value"`
	}
	c.Do("GET", c.B("/inventory/stock"), nil, &stock)
	if len(stock.Rows) != 1 || stock.Rows[0].Qty != "18" || stock.Rows[0].Value != "540000" || stock.TotalValue != "540000" {
		t.Fatalf("stock: %+v", stock)
	}
	var card struct {
		ClosingQty string `json:"closing_qty"`
		Lines      []struct {
			BalanceQty string `json:"balance_qty"`
		}
	}
	c.Do("GET", c.B("/inventory/stock-card?item_id="+kopi.ID+"&from=2026-12-01&to=2026-12-31"), nil, &card)
	if len(card.Lines) != 2 || card.ClosingQty != "18" || card.Lines[0].BalanceQty != "24" {
		t.Fatalf("card: %+v", card)
	}
	var low []struct{ Code string }
	c.Do("GET", c.B("/inventory/low-stock"), nil, &low)
	if len(low) != 1 || low[0].Code != "ITEM-0001" {
		t.Fatalf("low stock: %+v", low)
	}

	// The item can't be deleted or switch costing once stock moved.
	if st, _ := c.Raw("DELETE", c.B("/items/"+kopi.ID), nil); st != 409 {
		t.Fatalf("delete moved item: %d", st)
	}
	if st, _ := c.Raw("PUT", c.B("/items/"+kopi.ID), map[string]any{"name": "Kopi", "unit_id": unit["PCS"], "costing_method": "average"}); st != 409 {
		t.Fatalf("costing change: %d", st)
	}

	// Transfer and stock count through the API.
	var wh2 struct{ ID string }
	c.Do("POST", c.B("/warehouses"), map[string]any{"code": "TOKO", "name": "Toko"}, &wh2)
	var tr struct{ ID, Status string }
	c.Do("POST", c.B("/stock-transfers"), map[string]any{"date": "2026-12-03", "from_warehouse_id": whs[0].ID, "to_warehouse_id": wh2.ID,
		"lines": []map[string]any{{"item_id": kopi.ID, "qty": "8"}}}, &tr)
	if tr.Status != "received" {
		t.Fatalf("transfer: %+v", tr)
	}
	var cnt struct{ ID, Status string }
	c.Do("POST", c.B("/stock-counts"), map[string]any{"date": "2026-12-04", "warehouse_id": wh2.ID,
		"lines": []map[string]any{{"item_id": kopi.ID, "counted_qty": "7"}}}, &cnt)
	c.Do("POST", c.B("/stock-counts/"+cnt.ID+"/post"), nil, &cnt)
	if cnt.Status != "posted" {
		t.Fatalf("count: %+v", cnt)
	}
	c.Do("GET", c.B("/inventory/stock?warehouse_id="+wh2.ID), nil, &stock)
	if len(stock.Rows) != 1 || stock.Rows[0].Qty != "7" || stock.Rows[0].Value != "210000" {
		t.Fatalf("branch stock: %+v", stock)
	}
	var accts []struct{ Code, Balance string }
	c.Do("GET", c.B("/accounts?as_of=2026-12-31"), nil, &accts)
	for _, a := range accts {
		if a.Code == "1-1300" && a.Balance != "510000" {
			t.Fatalf("inventory account %s", a.Balance)
		}
	}
}
