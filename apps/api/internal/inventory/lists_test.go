package inventory_test

import (
	"strings"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestStockDocumentListsAndGaps(t *testing.T) {
	c := apitest.New(t)
	var whs []struct {
		ID        string
		IsDefault bool `json:"is_default"`
	}
	c.Do("GET", c.B("/warehouses"), nil, &whs)
	main := whs[0].ID
	var wh2 struct{ ID string }
	c.Do("POST", c.B("/warehouses"), map[string]any{"code": "TOKO", "name": "Toko"}, &wh2)
	var units []struct{ ID, Code string }
	c.Do("GET", c.B("/units"), nil, &units)
	var item struct{ ID string }
	c.Do("POST", c.B("/items"), map[string]any{"name": "Beras", "unit_id": units[0].ID, "min_stock": "5"}, &item)

	c.Do("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-11-02", "warehouse_id": main, "memo": "awal",
		"lines": []map[string]any{{"item_id": item.ID, "qty": "10", "unit_cost": "1000"}}}, nil)
	c.Do("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-11-03", "warehouse_id": main, "memo": "rusak",
		"lines": []map[string]any{{"item_id": item.ID, "qty": "-1"}}}, nil)

	rng := "?from=2026-11-01&to=2026-11-30"
	var adjs []struct {
		Number        string
		WarehouseName string `json:"warehouse_name"`
		Total         string
		LineCount     int `json:"line_count"`
	}
	c.Do("GET", c.B("/stock-adjustments"+rng), nil, &adjs)
	if len(adjs) != 2 || adjs[0].WarehouseName != "Gudang Utama" || adjs[0].Total != "-1000" || adjs[1].Total != "10000" || adjs[0].LineCount != 1 {
		t.Fatalf("adjustments: %+v", adjs)
	}
	var paged struct {
		Rows  []struct{ Memo string }
		Total int
	}
	c.Do("GET", c.B("/stock-adjustments"+rng+"&limit=1&offset=0"), nil, &paged)
	if paged.Total != 2 || len(paged.Rows) != 1 {
		t.Fatalf("paged: %+v", paged)
	}
	c.Do("GET", c.B("/stock-adjustments"+rng+"&q=rusak&limit=10"), nil, &paged)
	if paged.Total != 1 || paged.Rows[0].Memo != "rusak" {
		t.Fatalf("search: %+v", paged)
	}
	c.Do("GET", c.B("/stock-adjustments"+rng+"&status=void&limit=10"), nil, &paged)
	if paged.Total != 0 {
		t.Fatalf("status filter: %+v", paged)
	}

	// Transfer left in transit, then edited.
	var tr struct {
		ID, Status string
		Lines      []struct{ Qty string }
	}
	c.Do("POST", c.B("/stock-transfers"), map[string]any{"date": "2026-11-04", "from_warehouse_id": main, "to_warehouse_id": wh2.ID,
		"receive_now": false, "lines": []map[string]any{{"item_id": item.ID, "qty": "2"}}}, &tr)
	if tr.Status != "in_transit" {
		t.Fatalf("transfer: %+v", tr)
	}
	c.Do("PUT", c.B("/stock-transfers/"+tr.ID), map[string]any{"date": "2026-11-05", "from_warehouse_id": main, "to_warehouse_id": wh2.ID,
		"lines": []map[string]any{{"item_id": item.ID, "qty": "3"}}}, &tr)
	if tr.Status != "in_transit" || len(tr.Lines) != 1 || tr.Lines[0].Qty != "3" {
		t.Fatalf("edited transfer: %+v", tr)
	}
	var stock struct {
		Rows []struct {
			WarehouseID string `json:"warehouse_id"`
			Qty         string
		}
	}
	c.Do("GET", c.B("/inventory/stock?warehouse_id="+main), nil, &stock)
	if len(stock.Rows) != 1 || stock.Rows[0].Qty != "6" {
		t.Fatalf("stock after edit: %+v", stock)
	}
	var trs []struct {
		WarehouseName   string `json:"warehouse_name"`
		ToWarehouseName string `json:"to_warehouse_name"`
		Total           string
	}
	c.Do("GET", c.B("/stock-transfers"+rng), nil, &trs)
	if len(trs) != 1 || trs[0].ToWarehouseName != "Toko" || trs[0].Total != "3000" {
		t.Fatalf("transfers: %+v", trs)
	}
	c.Do("POST", c.B("/stock-transfers/"+tr.ID+"/receive"), map[string]any{"date": "2026-11-06"}, nil)
	if st, _ := c.Raw("PUT", c.B("/stock-transfers/"+tr.ID), map[string]any{"date": "2026-11-05", "from_warehouse_id": main, "to_warehouse_id": wh2.ID,
		"lines": []map[string]any{{"item_id": item.ID, "qty": "1"}}}); st != 409 {
		t.Fatalf("edit received transfer: %d", st)
	}

	// Book quantity for a count.
	var cnt struct{ ID string }
	c.Do("POST", c.B("/stock-counts"), map[string]any{"date": "2026-11-20", "warehouse_id": main,
		"lines": []map[string]any{{"item_id": item.ID, "counted_qty": "5"}}}, &cnt)
	var book struct {
		Rows []struct {
			BookQty string `json:"book_qty"`
			OnCount bool   `json:"on_count"`
		}
	}
	c.Do("GET", c.B("/stock-counts/"+cnt.ID+"/book"), nil, &book)
	if len(book.Rows) != 1 || book.Rows[0].BookQty != "6" || !book.Rows[0].OnCount {
		t.Fatalf("book: %+v", book)
	}
	c.Do("GET", c.B("/stock-counts/"+cnt.ID+"/book?date=2026-11-02"), nil, &book)
	if book.Rows[0].BookQty != "10" {
		t.Fatalf("book at date: %+v", book)
	}
	var counts []struct{ Status string }
	c.Do("GET", c.B("/stock-counts"+rng), nil, &counts)
	if len(counts) != 1 || counts[0].Status != "draft" {
		t.Fatalf("counts: %+v", counts)
	}

	// Low stock per warehouse: Toko has 3, Utama has 6, minimum 5.
	var low []struct {
		WarehouseName string `json:"warehouse_name"`
		Qty           string
	}
	c.Do("GET", c.B("/inventory/low-stock?by_warehouse=1"), nil, &low)
	if len(low) != 1 || low[0].WarehouseName != "Toko" || low[0].Qty != "3" {
		t.Fatalf("low stock by warehouse: %+v", low)
	}

	// Exports.
	for _, path := range []string{"/inventory/stock?format=csv", "/inventory/stock-card?format=xlsx&from=2026-11-01&to=2026-11-30&item_id=" + item.ID} {
		st, body := c.Raw("GET", c.B(path), nil)
		if st != 200 || len(body) == 0 {
			t.Fatalf("%s: %d", path, st)
		}
		if strings.Contains(path, "csv") && !strings.Contains(string(body), "Beras") {
			t.Fatalf("csv: %s", body)
		}
	}

	// Default warehouse and archived filter.
	c.Do("PUT", c.B("/warehouses/"+wh2.ID+"/default"), nil, nil)
	c.Do("GET", c.B("/warehouses"), nil, &whs)
	if whs[0].ID != wh2.ID || !whs[0].IsDefault || whs[1].IsDefault {
		t.Fatalf("default: %+v", whs)
	}
	var w3 struct{ ID string }
	c.Do("POST", c.B("/warehouses"), map[string]any{"code": "LAMA", "name": "Lama"}, &w3)
	c.Do("PUT", c.B("/warehouses/"+w3.ID), map[string]any{"code": "LAMA", "name": "Lama", "is_archived": true}, nil)
	if st, _ := c.Raw("PUT", c.B("/warehouses/"+w3.ID+"/default"), nil); st != 409 {
		t.Fatalf("archived default: %d", st)
	}
	c.Do("GET", c.B("/warehouses?archived=1"), nil, &whs)
	if len(whs) != 1 || whs[0].ID != w3.ID {
		t.Fatalf("archived warehouses: %+v", whs)
	}
	c.Do("GET", c.B("/warehouses?archived=0"), nil, &whs)
	if len(whs) != 2 {
		t.Fatalf("active warehouses: %+v", whs)
	}
}
