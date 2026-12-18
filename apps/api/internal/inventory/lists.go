package inventory

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// docTable describes a stock document table for the list endpoints.
type docTable struct {
	table, lines, fk, warehouse, toWarehouse string
}

var docTables = map[string]docTable{
	"stock_adjustments": {"stock_adjustments", "stock_adjustment_lines", "adjustment_id", "warehouse_id", ""},
	"stock_transfers":   {"stock_transfers", "stock_transfer_lines", "transfer_id", "from_warehouse_id", "to_warehouse_id"},
	"stock_counts":      {"stock_counts", "stock_count_lines", "count_id", "warehouse_id", ""},
}

// DocRow is a stock document in a list. For transfers WarehouseID is the
// source warehouse and ToWarehouseID the destination.
type DocRow struct {
	ID              uuid.UUID  `json:"id"`
	Number          string     `json:"number"`
	Date            datex.Date `json:"date"`
	Status          string     `json:"status"`
	Memo            string     `json:"memo"`
	WarehouseID     uuid.UUID  `json:"warehouse_id"`
	WarehouseName   string     `json:"warehouse_name"`
	ToWarehouseID   *uuid.UUID `json:"to_warehouse_id,omitempty"`
	ToWarehouseName string     `json:"to_warehouse_name,omitempty"`
	// Total is the value moved (sum of line total_cost; signed for adjustments
	// and counts). LineCount is the number of lines.
	Total     money.D `json:"total"`
	LineCount int     `json:"line_count"`
}

// listDocs serves GET /stock-adjustments|transfers|counts with ?from&to
// (default this month), ?q (number or memo), ?status and paging. Without
// limit/offset the response is the plain array as before; with either it is
// {rows, total}.
func (h *handlers) listDocs(t docTable) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		qv := r.URL.Query()
		from, to := ledger.DateRange(r)
		paged := qv.Has("limit") || qv.Has("offset")
		limit, offset := 1000, 0
		if v, err := strconv.Atoi(qv.Get("limit")); err == nil && v > 0 && v <= 500 {
			limit = v
		} else if paged {
			limit = 50
		}
		if v, err := strconv.Atoi(qv.Get("offset")); err == nil && v >= 0 {
			offset = v
		}
		search := ""
		if v := strings.TrimSpace(qv.Get("q")); v != "" {
			search = "%" + v + "%"
		}
		toCols, toJoin := "NULL::uuid, ''::text", ""
		if t.toWarehouse != "" {
			toCols, toJoin = "d."+t.toWarehouse+", w2.name", " JOIN warehouses w2 ON w2.id = d."+t.toWarehouse
		}
		rows, err := h.d.Pool.Query(r.Context(), `
			SELECT d.id, d.number, d.date, d.status, d.memo, d.`+t.warehouse+`, w.name, `+toCols+`,
			       COALESCE(l.total, 0), COALESCE(l.n, 0), count(*) OVER ()
			FROM `+t.table+` d JOIN warehouses w ON w.id = d.`+t.warehouse+toJoin+`
			LEFT JOIN LATERAL (SELECT sum(total_cost) AS total, count(*) AS n FROM `+t.lines+` x WHERE x.`+t.fk+` = d.id) l ON true
			WHERE d.business_id = $1 AND d.date BETWEEN $2 AND $3
			  AND ($4 = '' OR d.status = $4)
			  AND ($5 = '' OR d.number ILIKE $5 OR d.memo ILIKE $5)
			ORDER BY d.date DESC, d.number DESC
			LIMIT $6 OFFSET $7`, tenancy.From(r.Context()).ID, from, to, qv.Get("status"), search, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []DocRow{}
		total := 0
		for rows.Next() {
			var d DocRow
			var toName string
			if err := rows.Scan(&d.ID, &d.Number, &d.Date.Time, &d.Status, &d.Memo, &d.WarehouseID, &d.WarehouseName,
				&d.ToWarehouseID, &toName, &d.Total, &d.LineCount, &total); err != nil {
				return err
			}
			d.ToWarehouseName = toName
			out = append(out, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if paged {
			if len(out) == 0 && offset > 0 {
				// count(*) OVER () has no row to ride on past the end.
				if err := h.d.Pool.QueryRow(r.Context(), `SELECT count(*) FROM `+t.table+` d WHERE d.business_id = $1 AND d.date BETWEEN $2 AND $3
					AND ($4 = '' OR d.status = $4) AND ($5 = '' OR d.number ILIKE $5 OR d.memo ILIKE $5)`,
					tenancy.From(r.Context()).ID, from, to, qv.Get("status"), search).Scan(&total); err != nil {
					return err
				}
			}
			httpjson.OK(w, map[string]any{"rows": out, "total": total})
			return nil
		}
		httpjson.OK(w, out)
		return nil
	}
}

func (h *handlers) updateTransfer(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var t Transfer
	if err := httpjson.Decode(r, &t); err != nil {
		return err
	}
	t.ID = id
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return UpdateTransfer(ctx, tx, &t) }); err != nil {
		return err
	}
	out, err := GetTransfer(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

// BookRow is an item's book quantity in a count's warehouse.
type BookRow struct {
	ItemID    uuid.UUID `json:"item_id"`
	ItemCode  string    `json:"item_code"`
	ItemName  string    `json:"item_name"`
	BookQty   money.D   `json:"book_qty"`
	BookValue money.D   `json:"book_value"`
	// OnCount is true when the item is a line of the count.
	OnCount bool `json:"on_count"`
}

// countBook serves GET /stock-counts/{id}/book?date=: the book quantity per
// item in the count's warehouse at the end of date (default the count's
// date), ignoring the count's own adjustment. It lists the count's items and
// every other stocked item with stock there.
func (h *handlers) countBook(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := GetCount(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	date := c.Date.Time
	if v := r.URL.Query().Get("date"); v != "" {
		if date, err = time.Parse(datex.Layout, v); err != nil {
			return httpjson.Invalid(map[string]string{"date": "invalid_date"})
		}
	}
	rows, err := h.d.Pool.Query(ctx, `
		WITH book AS (
			SELECT item_id, sum(qty_in - qty_out) AS qty, sum(CASE WHEN qty_in > 0 THEN total_cost ELSE -total_cost END) AS value
			FROM stock_moves WHERE business_id = $1 AND warehouse_id = $2 AND date <= $3
			  AND NOT (source_type = $5 AND source_id = $4)
			GROUP BY item_id),
		counted AS (SELECT DISTINCT item_id FROM stock_count_lines WHERE count_id = $4)
		SELECT i.id, i.code, i.name, COALESCE(b.qty, 0), COALESCE(b.value, 0), c.item_id IS NOT NULL
		FROM items i LEFT JOIN book b ON b.item_id = i.id LEFT JOIN counted c ON c.item_id = i.id
		WHERE i.business_id = $1 AND (c.item_id IS NOT NULL OR (i.track_stock AND COALESCE(b.qty, 0) <> 0))
		ORDER BY lower(i.name), i.code`, tenancy.From(ctx).ID, c.WarehouseID, date, id, SourceCount)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []BookRow{}
	for rows.Next() {
		var b BookRow
		if err := rows.Scan(&b.ItemID, &b.ItemCode, &b.ItemName, &b.BookQty, &b.BookValue, &b.OnCount); err != nil {
			return err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"date": datex.Of(date), "warehouse_id": c.WarehouseID, "rows": out})
	return nil
}

// setDefaultWarehouse serves PUT /warehouses/{id}/default.
func (h *handlers) setDefaultWarehouse(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		var code string
		var archived bool
		if err := tx.QueryRow(ctx, `SELECT code, is_archived FROM warehouses WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).Scan(&code, &archived); err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if archived {
			return httpjson.Conflict("warehouse_archived", "an archived warehouse can't be the default")
		}
		if _, err := tx.Exec(ctx, `UPDATE warehouses SET is_default = false, updated_at = now() WHERE business_id = $1 AND is_default AND id <> $2`, b.ID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE warehouses SET is_default = true, updated_at = now() WHERE business_id = $1 AND id = $2`, b.ID, id); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "update", Entity: "warehouse", EntityID: id, Summary: code + " default"}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

// --- exports ---

func reportLang(r *http.Request) string {
	l := r.URL.Query().Get("lang")
	if l == "" {
		l = tenancy.From(r.Context()).Locale
	}
	if l != "en" {
		l = "id"
	}
	return l
}

func tr(lang, id, en string) string {
	if lang == "en" {
		return en
	}
	return id
}

// wantsFile reports whether ?format asks for a file (xlsx, csv, pdf); plain
// JSON keeps each endpoint's own response shape.
func wantsFile(r *http.Request) (bool, error) {
	f, err := export.FormatFrom(r)
	return f != export.JSON, err
}

func newReport(r *http.Request, kind, title, period, file string) *export.Report {
	b := tenancy.From(r.Context())
	lang := reportLang(r)
	fb := b
	fb.Locale = lang
	return &export.Report{Kind: kind, Title: title, Business: b.Name, Period: period, Lang: lang, Footer: app.Footer(fb),
		FileName: file, GeneratedAt: time.Now().UTC()}
}

func stockReport(r *http.Request, rows []StockRow, total money.D) *export.Report {
	lang := reportLang(r)
	asOf := time.Now().Format(datex.Layout)
	rep := newReport(r, "stock_on_hand", tr(lang, "Stok Persediaan", "Stock on Hand"), tr(lang, "Per ", "As of ")+asOf,
		tr(lang, "Stok_Persediaan_", "Stock_on_Hand_")+asOf)
	rep.Columns = []export.Column{
		{Key: "code", Label: tr(lang, "Kode", "Code"), Type: export.Text, Width: 1.2},
		{Key: "name", Label: tr(lang, "Barang", "Item"), Type: export.Text},
		{Key: "warehouse", Label: tr(lang, "Gudang", "Warehouse"), Type: export.Text, Width: 2},
		{Key: "qty", Label: tr(lang, "Kuantitas", "Quantity"), Type: export.Number},
		{Key: "avg_cost", Label: tr(lang, "Biaya rata-rata", "Average cost"), Type: export.Money},
		{Key: "value", Label: tr(lang, "Nilai", "Value"), Type: export.Money},
	}
	for _, s := range rows {
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{s.ItemCode, s.ItemName, s.WarehouseName, s.Qty, s.AvgCost, s.Value}})
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{"Total", nil, nil, nil, nil, total}}}
	return rep
}

func stockCardReport(r *http.Request, itemLabel string, from, to time.Time, oq, ov, cq, cv money.D, lines []CardLine) *export.Report {
	lang := reportLang(r)
	period := from.Format(datex.Layout) + " - " + to.Format(datex.Layout)
	rep := newReport(r, "stock_card", tr(lang, "Kartu Stok", "Stock Card")+" "+itemLabel, period,
		tr(lang, "Kartu_Stok_", "Stock_Card_")+from.Format(datex.Layout)+"_"+to.Format(datex.Layout))
	rep.Landscape = true
	rep.Columns = []export.Column{
		{Key: "date", Label: tr(lang, "Tanggal", "Date"), Type: export.Date},
		{Key: "number", Label: tr(lang, "Nomor", "Number"), Type: export.Text, Width: 2},
		{Key: "source", Label: tr(lang, "Sumber", "Source"), Type: export.Text, Width: 2},
		{Key: "in", Label: tr(lang, "Masuk", "In"), Type: export.Number},
		{Key: "out", Label: tr(lang, "Keluar", "Out"), Type: export.Number},
		{Key: "unit_cost", Label: tr(lang, "Biaya satuan", "Unit cost"), Type: export.Money},
		{Key: "value", Label: tr(lang, "Nilai", "Value"), Type: export.Money},
		{Key: "balance_qty", Label: tr(lang, "Saldo kuantitas", "Balance qty"), Type: export.Number},
		{Key: "balance_value", Label: tr(lang, "Saldo nilai", "Balance value"), Type: export.Money},
	}
	rep.Add(export.Row{Kind: export.KindSubtotal, Bold: true, Values: []any{from, tr(lang, "Saldo awal", "Opening balance"), nil, nil, nil, nil, nil, oq, ov}})
	for _, l := range lines {
		rep.Add(export.Row{Kind: export.KindLine, Values: []any{l.Date, l.SourceNumber, l.SourceType, l.QtyIn, l.QtyOut, l.UnitCost, l.Value, l.BalanceQty, l.BalanceValue}})
	}
	rep.Totals = []export.Row{{Kind: export.KindTotal, Bold: true, Values: []any{to, tr(lang, "Saldo akhir", "Closing balance"), nil, nil, nil, nil, nil, cq, cv}}}
	return rep
}
