package sales

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// ---- shared header persistence for quotes, orders and invoices ----

var pricedCols = []string{"contact_id", "reference", "notes", "terms", "salesperson_id", "warehouse_id", "prices_include_tax",
	"transaction_type", "transaction_code", "discount_percent", "discount_amount", "subtotal", "discount_total", "dpp", "other_dpp",
	"ppn", "ppnbm", "total", "withholding", "amount_due", "taxes"}

func (d *Doc) pricedVals() []any {
	if d.Taxes == nil {
		d.Taxes = []tax.TaxAmount{}
	}
	taxes, _ := json.Marshal(d.Taxes)
	return []any{d.ContactID, d.Reference, d.Notes, d.Terms, d.SalespersonID, d.WarehouseID, d.inclusive(),
		d.TransactionType, d.TransactionCode, d.Discount.Percent, d.Discount.Amount, d.Subtotal, d.DiscountTotal, d.DPP, d.OtherDPP,
		d.PPN, d.PPnBM, d.Total, d.Withholding, d.AmountDue, taxes}
}

type pricedScan struct {
	incl  bool
	taxes []byte
}

func (d *Doc) pricedDest(s *pricedScan) []any {
	return []any{&d.ContactID, &d.Reference, &d.Notes, &d.Terms, &d.SalespersonID, &d.WarehouseID, &s.incl,
		&d.TransactionType, &d.TransactionCode, &d.Discount.Percent, &d.Discount.Amount, &d.Subtotal, &d.DiscountTotal, &d.DPP, &d.OtherDPP,
		&d.PPN, &d.PPnBM, &d.Total, &d.Withholding, &d.AmountDue, &s.taxes}
}

func (d *Doc) finishScan(s pricedScan) {
	d.PricesIncludeTax = &s.incl
	d.Taxes = []tax.TaxAmount{}
	_ = json.Unmarshal(s.taxes, &d.Taxes)
}

// pricedSelect is the SELECT list for a priced header with alias h,
// prefixed by extra columns.
func pricedSelect(extra ...string) string {
	cols := append([]string{"h.id", "h.number", "h.date", "c.name"}, extra...)
	for _, c := range pricedCols {
		cols = append(cols, "h."+c)
	}
	return strings.Join(cols, ", ")
}

// upsertRow inserts (id == Nil, returning the new id) or updates a row of
// the business with cols = vals.
func upsertRow(ctx context.Context, q dbx.Querier, table string, id *uuid.UUID, cols []string, vals []any) error {
	b := tenancy.From(ctx)
	if *id == uuid.Nil {
		ph := make([]string, len(cols))
		for i := range cols {
			ph[i] = "$" + strconv.Itoa(i+2)
		}
		var createdBy *uuid.UUID
		if b.UserID != uuid.Nil {
			createdBy = &b.UserID
		}
		args := append([]any{b.ID}, vals...)
		args = append(args, createdBy)
		return q.QueryRow(ctx, fmt.Sprintf(`INSERT INTO %s (business_id, %s, created_by) VALUES ($1, %s, $%d) RETURNING id`,
			table, strings.Join(cols, ", "), strings.Join(ph, ", "), len(cols)+2), args...).Scan(id)
	}
	sets := make([]string, len(cols))
	for i, c := range cols {
		sets[i] = c + " = $" + strconv.Itoa(i+3)
	}
	args := append([]any{b.ID, *id}, vals...)
	_, err := q.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s, updated_at = now() WHERE business_id = $1 AND id = $2`, table, strings.Join(sets, ", ")), args...)
	return err
}

// checkRefs validates the optional salesperson and warehouse.
func checkRefs(ctx context.Context, q dbx.Querier, salesperson, warehouse *uuid.UUID) error {
	b := tenancy.From(ctx)
	if salesperson != nil {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE business_id = $1 AND user_id = $2)`, b.ID, *salesperson).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpjson.Invalid(map[string]string{"salesperson_id": "not_a_member"})
		}
	}
	if warehouse != nil {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM warehouses WHERE business_id = $1 AND id = $2)`, b.ID, *warehouse).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return httpjson.Invalid(map[string]string{"warehouse_id": "not_found"})
		}
	}
	return nil
}

// checkEditKeepsLinks refuses an edit that removes or shrinks lines later
// documents already took from.
func checkEditKeepsLinks(ctx context.Context, q dbx.Querier, cs []consumption, old, new []Line) error {
	ids := make([]uuid.UUID, len(old))
	for i, l := range old {
		ids[i] = l.ID
	}
	newQty := map[uuid.UUID]money.D{}
	for _, l := range new {
		newQty[l.ID] = l.Qty
	}
	for _, c := range cs {
		used, err := c.used(ctx, q, ids, uuid.Nil)
		if err != nil {
			return err
		}
		for id, u := range used {
			nq, ok := newQty[id]
			if u.IsPositive() && (!ok || nq.LessThan(u)) {
				return httpjson.Conflict("line_already_converted", "a line already used by a later document cannot be removed or reduced below what was used")
			}
		}
	}
	return nil
}

// linkedRemaining checks every line linked to a source line has enough left.
// get returns the remaining quantity of a source line (excluding docID).
func linkedRemaining(lines []Line, link func(Line) *uuid.UUID, get func(uuid.UUID) (money.D, error)) error {
	want := map[uuid.UUID]money.D{}
	idx := map[uuid.UUID]int{}
	for i, l := range lines {
		if s := link(l); s != nil {
			want[*s] = want[*s].Add(l.Qty)
			idx[*s] = i
		}
	}
	for src, qty := range want {
		rem, err := get(src)
		if err != nil {
			return err
		}
		if qty.GreaterThan(rem) {
			return httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.qty", idx[src]): "exceeds_remaining"})
		}
	}
	return nil
}

func lockOld(ctx context.Context, q dbx.Querier, table string, id uuid.UUID) (string, time.Time, string, error) {
	var number, state string
	var date time.Time
	err := q.QueryRow(ctx, `SELECT number, date, state FROM `+table+` WHERE business_id = $1 AND id = $2 FOR UPDATE`, tenancy.From(ctx).ID, id).
		Scan(&number, &date, &state)
	if dbx.IsNoRows(err) {
		return "", date, "", httpjson.ErrNotFound
	}
	if err == nil && state == "void" {
		err = httpjson.Conflict("document_void", "this document is void")
	}
	if err == nil {
		err = tenancy.CheckLockDate(ctx, date)
	}
	return number, date, state, err
}

// ---- quotes ----

// Quote is a sales quotation (penawaran). It posts nothing.
type Quote struct {
	Doc
	ExpiryDate datex.Date `json:"expiry_date"`
	State      string     `json:"state"`  // open, accepted, declined, void
	Status     string     `json:"status"` // state, or ordered / partially_ordered
	// Progress is how much of each line was ordered (or invoiced through
	// POST /quotes/{id}/invoice) and what is left.
	Progress []LineRemaining `json:"progress"`
}

// LineRemaining is how much of a quote or delivery line later documents
// took (Used: ordered for a quote line, invoiced for a delivery line) and
// what is left to convert.
type LineRemaining struct {
	LineID    uuid.UUID `json:"line_id"`
	Qty       money.D   `json:"qty"`
	Used      money.D   `json:"used"`
	Remaining money.D   `json:"remaining"`
}

func lineRemaining(lines []Line, remaining map[uuid.UUID]money.D) []LineRemaining {
	out := make([]LineRemaining, len(lines))
	for i, l := range lines {
		r, ok := remaining[l.ID]
		if !ok {
			r = l.Qty
		}
		out[i] = LineRemaining{LineID: l.ID, Qty: l.Qty, Used: l.Qty.Sub(r), Remaining: r}
	}
	return out
}

// SaveQuote creates (q.ID == Nil) or updates a quote.
func SaveQuote(ctx context.Context, q dbx.Querier, x *Quote) error {
	f := map[string]string{}
	x.validateHeader(f)
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, x.Date.Time); err != nil {
		return err
	}
	if err := x.loadContact(ctx, q); err != nil {
		return err
	}
	if err := checkRefs(ctx, q, x.SalespersonID, x.WarehouseID); err != nil {
		return err
	}
	if err := x.compute(ctx, q); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	action := "create"
	if x.ID == uuid.Nil {
		n, err := numbering.Next(ctx, q, b.ID, "sales_quote", x.Date.Time)
		if err != nil {
			return err
		}
		x.Number, x.State = n, "open"
	} else {
		action = "update"
		var err error
		if x.Number, _, x.State, err = lockOld(ctx, q, "sales_quotes", x.ID); err != nil {
			return err
		}
		old, err := readLines(ctx, q, tQuoteLines, x.ID)
		if err != nil {
			return err
		}
		if err := checkEditKeepsLinks(ctx, q, []consumption{quoteOrdered}, old, x.Lines); err != nil {
			return err
		}
	}
	cols := append([]string{"number", "date", "expiry_date", "state"}, pricedCols...)
	vals := append([]any{x.Number, x.Date.Time, x.ExpiryDate.Ptr(), x.State}, x.pricedVals()...)
	if err := upsertRow(ctx, q, "sales_quotes", &x.ID, cols, vals); err != nil {
		return err
	}
	if err := writeLines(ctx, q, tQuoteLines, x.ID, x.Lines); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: "sales_quote", EntityID: x.ID, Summary: x.Number + " Rp" + x.Total.StringFixed(0)})
}

// GetQuote loads a quote with its lines.
func GetQuote(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Quote, error) {
	x := &Quote{}
	var s pricedScan
	var exp *time.Time
	dest := append([]any{&x.ID, &x.Number, &x.Date.Time, &x.ContactName, &exp, &x.State}, x.pricedDest(&s)...)
	err := q.QueryRow(ctx, `SELECT `+pricedSelect("h.expiry_date", "h.state")+` FROM sales_quotes h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1 AND h.id = $2`, tenancy.From(ctx).ID, id).Scan(dest...)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.finishScan(s)
	if exp != nil {
		x.ExpiryDate = datex.Of(*exp)
	}
	if x.Lines, err = readLines(ctx, q, tQuoteLines, id); err != nil {
		return nil, err
	}
	x.Status = x.State
	rem, err := quoteRemaining(ctx, q, x, uuid.Nil)
	if err != nil {
		return nil, err
	}
	x.Progress = lineRemaining(x.Lines, rem)
	if x.State != "void" {
		x.Status = progress(x.State, x.Lines, rem, "ordered")
	}
	return x, nil
}

// progress names how far a document's lines were converted.
func progress(state string, lines []Line, remaining map[uuid.UUID]money.D, done string) string {
	any, all := false, true
	for _, l := range lines {
		r := remaining[l.ID]
		if r.LessThan(l.Qty) {
			any = true
		}
		if r.IsPositive() {
			all = false
		}
	}
	switch {
	case all && len(lines) > 0:
		return done
	case any:
		return "partially_" + done
	}
	return state
}

func quoteRemaining(ctx context.Context, q dbx.Querier, x *Quote, exclude uuid.UUID) (map[uuid.UUID]money.D, error) {
	ids := make([]uuid.UUID, len(x.Lines))
	for i, l := range x.Lines {
		ids[i] = l.ID
	}
	used, err := quoteOrdered.used(ctx, q, ids, exclude)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]money.D{}
	for _, l := range x.Lines {
		out[l.ID] = l.Qty.Sub(used[l.ID])
	}
	return out, nil
}

// ---- orders ----

// LineProgress is how much of an order line was delivered and invoiced.
type LineProgress struct {
	LineID             uuid.UUID `json:"line_id"`
	Qty                money.D   `json:"qty"`
	Delivered          money.D   `json:"delivered"`
	Invoiced           money.D   `json:"invoiced"`
	RemainingToShip    money.D   `json:"remaining_to_ship"` // for a delivery or a direct invoice
	DeliveredNotBilled money.D   `json:"delivered_not_invoiced"`
}

// Order is a sales order. It posts nothing.
type Order struct {
	Doc
	QuoteID      *uuid.UUID     `json:"quote_id"`
	ExpectedDate datex.Date     `json:"expected_date"`
	State        string         `json:"state"`  // open, closed, void
	Status       string         `json:"status"` // open, partially_delivered, delivered, invoiced, closed, void
	Progress     []LineProgress `json:"progress"`
}

// SaveOrder creates or updates an order. Lines with quote_line_id take from
// that quote line's remaining quantity.
func SaveOrder(ctx context.Context, q dbx.Querier, x *Order) error {
	f := map[string]string{}
	x.validateHeader(f)
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, x.Date.Time); err != nil {
		return err
	}
	if err := x.loadContact(ctx, q); err != nil {
		return err
	}
	if err := checkRefs(ctx, q, x.SalespersonID, x.WarehouseID); err != nil {
		return err
	}
	if err := x.compute(ctx, q); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	if err := linkedRemaining(x.Lines, func(l Line) *uuid.UUID { return l.QuoteLineID }, func(src uuid.UUID) (money.D, error) {
		sl, _, err := readLine(ctx, q, tQuoteLines, src)
		if err != nil {
			return money.Zero, httpjson.Invalid(map[string]string{"quote_line_id": "not_found"})
		}
		used, err := quoteOrdered.usedOne(ctx, q, src, x.ID)
		return sl.Qty.Sub(used), err
	}); err != nil {
		return err
	}
	action := "create"
	if x.ID == uuid.Nil {
		n, err := numbering.Next(ctx, q, b.ID, "sales_order", x.Date.Time)
		if err != nil {
			return err
		}
		x.Number, x.State = n, "open"
	} else {
		action = "update"
		var err error
		if x.Number, _, x.State, err = lockOld(ctx, q, "sales_orders", x.ID); err != nil {
			return err
		}
		old, err := readLines(ctx, q, tOrderLines, x.ID)
		if err != nil {
			return err
		}
		if err := checkEditKeepsLinks(ctx, q, []consumption{orderDelivered, orderInvoiced}, old, x.Lines); err != nil {
			return err
		}
	}
	cols := append([]string{"number", "date", "expected_date", "quote_id", "state"}, pricedCols...)
	vals := append([]any{x.Number, x.Date.Time, x.ExpectedDate.Ptr(), x.QuoteID, x.State}, x.pricedVals()...)
	if err := upsertRow(ctx, q, "sales_orders", &x.ID, cols, vals); err != nil {
		return err
	}
	if err := writeLines(ctx, q, tOrderLines, x.ID, x.Lines); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: "sales_order", EntityID: x.ID, Summary: x.Number + " Rp" + x.Total.StringFixed(0)})
}

// GetOrder loads an order with its lines and fulfilment progress.
func GetOrder(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Order, error) {
	x := &Order{}
	var s pricedScan
	var exp *time.Time
	dest := append([]any{&x.ID, &x.Number, &x.Date.Time, &x.ContactName, &exp, &x.QuoteID, &x.State}, x.pricedDest(&s)...)
	err := q.QueryRow(ctx, `SELECT `+pricedSelect("h.expected_date", "h.quote_id", "h.state")+` FROM sales_orders h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1 AND h.id = $2`, tenancy.From(ctx).ID, id).Scan(dest...)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.finishScan(s)
	if exp != nil {
		x.ExpectedDate = datex.Of(*exp)
	}
	if x.Lines, err = readLines(ctx, q, tOrderLines, id); err != nil {
		return nil, err
	}
	if x.Progress, err = orderProgress(ctx, q, x.Lines); err != nil {
		return nil, err
	}
	x.Status = x.State
	if x.State == "open" {
		delivered, invoiced, shippedAny, all := true, true, false, len(x.Lines) > 0
		for _, p := range x.Progress {
			if p.RemainingToShip.IsPositive() {
				all = false
				delivered = false
			}
			if p.Invoiced.LessThan(p.Qty) {
				invoiced = false
			}
			if p.Delivered.IsPositive() || p.Invoiced.IsPositive() {
				shippedAny = true
			}
		}
		switch {
		case all && invoiced:
			x.Status = "invoiced"
		case all && delivered:
			x.Status = "delivered"
		case shippedAny:
			x.Status = "partially_delivered"
		}
	}
	return x, nil
}

func orderProgress(ctx context.Context, q dbx.Querier, lines []Line) ([]LineProgress, error) {
	ids := make([]uuid.UUID, len(lines))
	for i, l := range lines {
		ids[i] = l.ID
	}
	del, err := orderDelivered.used(ctx, q, ids, uuid.Nil)
	if err != nil {
		return nil, err
	}
	invDirect, err := orderInvoicedDirect.used(ctx, q, ids, uuid.Nil)
	if err != nil {
		return nil, err
	}
	inv, err := orderInvoiced.used(ctx, q, ids, uuid.Nil)
	if err != nil {
		return nil, err
	}
	out := make([]LineProgress, len(lines))
	for i, l := range lines {
		d, id, iv := del[l.ID], invDirect[l.ID], inv[l.ID]
		out[i] = LineProgress{LineID: l.ID, Qty: l.Qty, Delivered: d, Invoiced: iv,
			RemainingToShip: l.Qty.Sub(d).Sub(id), DeliveredNotBilled: d.Sub(iv.Sub(id))}
	}
	return out, nil
}

// ---- handlers ----

func (h *handlers) tx(r *http.Request, fn func(tx pgx.Tx) error) error {
	return dbx.WithTx(r.Context(), h.d.Pool, fn)
}

// listDocs lists headers of a priced document table.
func (h *handlers) listDocs(w http.ResponseWriter, r *http.Request, table string, statusExpr string) error {
	p, err := parseList(r)
	if err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	args := []any{b.ID}
	where := p.where("h", &args)
	if p.status != "" {
		args = append(args, p.status)
		where += fmt.Sprintf(" AND (%s) = $%d", statusExpr, len(args))
	}
	args = append(args, p.limit, p.offset)
	rows, err := h.d.Pool.Query(r.Context(), fmt.Sprintf(`
		SELECT h.id, h.number, h.date, h.contact_id, c.name, h.reference, h.total, h.state, (%s)
		FROM %s h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1%s ORDER BY h.date DESC, h.number DESC LIMIT $%d OFFSET $%d`,
		statusExpr, table, where, len(args)-1, len(args)), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type row struct {
		ID          uuid.UUID  `json:"id"`
		Number      string     `json:"number"`
		Date        datex.Date `json:"date"`
		ContactID   uuid.UUID  `json:"contact_id"`
		ContactName string     `json:"contact_name"`
		Reference   string     `json:"reference"`
		Total       money.D    `json:"total"`
		State       string     `json:"state"`
		Status      string     `json:"status"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Number, &x.Date.Time, &x.ContactID, &x.ContactName, &x.Reference, &x.Total, &x.State, &x.Status); err != nil {
			return err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) listQuotes(w http.ResponseWriter, r *http.Request) error {
	return h.listDocs(w, r, "sales_quotes", "h.state")
}

func (h *handlers) createQuote(w http.ResponseWriter, r *http.Request) error {
	var x Quote
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = uuid.Nil
	if err := h.tx(r, func(tx pgx.Tx) error { return SaveQuote(r.Context(), tx, &x) }); err != nil {
		return err
	}
	return h.respondQuote(w, r, x.ID, http.StatusCreated)
}

func (h *handlers) respondQuote(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) error {
	x, err := GetQuote(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.Write(w, status, x)
	return nil
}

func (h *handlers) getQuote(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.respondQuote(w, r, id, http.StatusOK)
}

func (h *handlers) updateQuote(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var x Quote
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = id
	if err := h.tx(r, func(tx pgx.Tx) error { return SaveQuote(r.Context(), tx, &x) }); err != nil {
		return err
	}
	return h.respondQuote(w, r, id, http.StatusOK)
}

func (h *handlers) setQuoteState(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		State string `json:"state"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if req.State != "open" && req.State != "accepted" && req.State != "declined" {
		return httpjson.Invalid(map[string]string{"state": "invalid"})
	}
	err = h.tx(r, func(tx pgx.Tx) error {
		number, _, _, err := lockOld(r.Context(), tx, "sales_quotes", id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE sales_quotes SET state = $3, updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(r.Context()).ID, id, req.State); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "sales_quote", EntityID: id, Summary: number + " " + req.State})
	})
	if err != nil {
		return err
	}
	return h.respondQuote(w, r, id, http.StatusOK)
}

// voidSimple voids a document that posts nothing, unless later documents
// took from its lines.
func voidSimple(ctx context.Context, q dbx.Querier, table, lineTable, entity string, id uuid.UUID, cs ...consumption) error {
	number, _, _, err := lockOld(ctx, q, table, id)
	if err != nil {
		return err
	}
	lines, err := readLines(ctx, q, lineTable, id)
	if err != nil {
		return err
	}
	if err := checkEditKeepsLinks(ctx, q, cs, lines, nil); err != nil {
		return httpjson.Conflict("has_later_documents", "void the documents created from this one first")
	}
	if _, err := q.Exec(ctx, `UPDATE `+table+` SET state = 'void', updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: entity, EntityID: id, Summary: number})
}

func (h *handlers) voidQuote(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error {
		return voidSimple(r.Context(), tx, "sales_quotes", tQuoteLines, "sales_quote", id, quoteOrdered)
	}); err != nil {
		return err
	}
	return h.respondQuote(w, r, id, http.StatusOK)
}

// ConvertRequest picks the date and lines for a conversion. Empty lines take
// everything remaining.
type ConvertRequest struct {
	Date      datex.Date    `json:"date"`
	Lines     []ConvertLine `json:"lines"`
	Reference string        `json:"reference"`
	Notes     string        `json:"notes"`
	// Draft makes the invoice a draft (invoice conversions only).
	Draft bool `json:"draft"`
}

func decodeConvert(r *http.Request) (ConvertRequest, error) {
	var req ConvertRequest
	if r.ContentLength == 0 {
		return req, nil
	}
	err := httpjson.Decode(r, &req)
	if req.Date.IsZero() {
		req.Date = datex.Of(today())
	}
	return req, err
}

func baseDoc(src Doc, date datex.Date) Doc {
	incl := src.inclusive()
	return Doc{Date: date, ContactID: src.ContactID, Reference: src.Reference, Notes: src.Notes, Terms: src.Terms,
		SalespersonID: src.SalespersonID, WarehouseID: src.WarehouseID, PricesIncludeTax: &incl,
		TransactionType: src.TransactionType, TransactionCode: src.TransactionCode, Discount: src.Discount}
}

// QuoteToOrder creates an order from a quote's remaining lines and marks the
// quote accepted.
func QuoteToOrder(ctx context.Context, q dbx.Querier, quoteID uuid.UUID, req ConvertRequest) (*Order, error) {
	qt, err := GetQuote(ctx, q, quoteID)
	if err != nil {
		return nil, err
	}
	if qt.State == "void" || qt.State == "declined" {
		return nil, httpjson.Conflict("document_void", "this quote is void or declined")
	}
	rem, err := quoteRemaining(ctx, q, qt, uuid.Nil)
	if err != nil {
		return nil, err
	}
	lines, err := pickLines(qt.Lines, rem, req.Lines, func(l *Line, src uuid.UUID) { l.QuoteLineID = &src })
	if err != nil {
		return nil, err
	}
	if req.Date.IsZero() {
		req.Date = datex.Of(today())
	}
	o := &Order{Doc: baseDoc(qt.Doc, req.Date), QuoteID: &qt.ID}
	if !qt.Discount.Amount.IsZero() && len(lines) != len(qt.Lines) {
		o.Discount.Amount = money.Zero // an amount discount does not carry to a partial order
	}
	o.Lines = lines
	if req.Reference != "" {
		o.Reference = req.Reference
	}
	if err := SaveOrder(ctx, q, o); err != nil {
		return nil, err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_quotes SET state = 'accepted', updated_at = now() WHERE business_id = $1 AND id = $2 AND state = 'open'`, tenancy.From(ctx).ID, qt.ID); err != nil {
		return nil, err
	}
	return o, nil
}

func (h *handlers) quoteToOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	req, err := decodeConvert(r)
	if err != nil {
		return err
	}
	var o *Order
	if err := h.tx(r, func(tx pgx.Tx) error { o, err = QuoteToOrder(r.Context(), tx, id, req); return err }); err != nil {
		return err
	}
	return h.respondOrder(w, r, o.ID, http.StatusCreated)
}

// QuoteToInvoice invoices a quote's remaining lines in one go. It goes
// through an order made from the quote (QuoteToOrder, then OrderToInvoice),
// so the quote, order and invoice lines stay linked and the remaining
// quantities of each stay right. Draft makes the invoice a draft.
func QuoteToInvoice(ctx context.Context, q dbx.Querier, quoteID uuid.UUID, req ConvertRequest) (*Invoice, *Order, error) {
	orderReq := req
	orderReq.Draft = false
	o, err := QuoteToOrder(ctx, q, quoteID, orderReq)
	if err != nil {
		return nil, nil, err
	}
	invReq := ConvertRequest{Date: req.Date, Reference: req.Reference, Notes: req.Notes, Draft: req.Draft}
	inv, err := OrderToInvoice(ctx, q, o.ID, invReq)
	if err != nil {
		return nil, nil, err
	}
	return inv, o, nil
}

func (h *handlers) quoteToInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	req, err := decodeConvert(r)
	if err != nil {
		return err
	}
	var inv *Invoice
	if err := h.tx(r, func(tx pgx.Tx) error { inv, _, err = QuoteToInvoice(r.Context(), tx, id, req); return err }); err != nil {
		return err
	}
	return h.respondInvoice(w, r, inv.ID, http.StatusCreated)
}

func (h *handlers) listOrders(w http.ResponseWriter, r *http.Request) error {
	return h.listDocs(w, r, "sales_orders", "h.state")
}

func (h *handlers) respondOrder(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) error {
	x, err := GetOrder(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.Write(w, status, x)
	return nil
}

func (h *handlers) createOrder(w http.ResponseWriter, r *http.Request) error {
	var x Order
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = uuid.Nil
	if err := h.tx(r, func(tx pgx.Tx) error { return SaveOrder(r.Context(), tx, &x) }); err != nil {
		return err
	}
	return h.respondOrder(w, r, x.ID, http.StatusCreated)
}

func (h *handlers) getOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.respondOrder(w, r, id, http.StatusOK)
}

func (h *handlers) updateOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var x Order
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = id
	if err := h.tx(r, func(tx pgx.Tx) error { return SaveOrder(r.Context(), tx, &x) }); err != nil {
		return err
	}
	return h.respondOrder(w, r, id, http.StatusOK)
}

func (h *handlers) closeOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = h.tx(r, func(tx pgx.Tx) error {
		number, _, _, err := lockOld(r.Context(), tx, "sales_orders", id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE sales_orders SET state = 'closed', updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(r.Context()).ID, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "sales_order", EntityID: id, Summary: number + " closed"})
	})
	if err != nil {
		return err
	}
	return h.respondOrder(w, r, id, http.StatusOK)
}

func (h *handlers) voidOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error {
		return voidSimple(r.Context(), tx, "sales_orders", tOrderLines, "sales_order", id, orderDelivered, orderInvoiced)
	}); err != nil {
		return err
	}
	return h.respondOrder(w, r, id, http.StatusOK)
}

func openOrder(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Order, map[uuid.UUID]money.D, error) {
	o, err := GetOrder(ctx, q, id)
	if err != nil {
		return nil, nil, err
	}
	if o.State != "open" {
		return nil, nil, httpjson.Conflict("order_not_open", "this order is closed or void")
	}
	rem := map[uuid.UUID]money.D{}
	for _, p := range o.Progress {
		rem[p.LineID] = p.RemainingToShip
	}
	return o, rem, nil
}

// OrderToDelivery creates a delivery for an order's undelivered quantities.
func OrderToDelivery(ctx context.Context, q dbx.Querier, orderID uuid.UUID, req ConvertRequest) (*Delivery, error) {
	o, rem, err := openOrder(ctx, q, orderID)
	if err != nil {
		return nil, err
	}
	lines, err := pickLines(o.Lines, rem, req.Lines, func(l *Line, src uuid.UUID) { l.OrderLineID = &src; l.QuoteLineID = nil })
	if err != nil {
		return nil, err
	}
	if req.Date.IsZero() {
		req.Date = datex.Of(today())
	}
	dl := &Delivery{Date: req.Date, ContactID: o.ContactID, OrderID: &o.ID, WarehouseID: o.WarehouseID, Reference: o.Reference, Notes: req.Notes, Lines: lines}
	if err := SaveDelivery(ctx, q, dl); err != nil {
		return nil, err
	}
	return dl, nil
}

// OrderToInvoice invoices an order's unshipped quantities directly (stock is
// issued by the invoice).
func OrderToInvoice(ctx context.Context, q dbx.Querier, orderID uuid.UUID, req ConvertRequest) (*Invoice, error) {
	o, rem, err := openOrder(ctx, q, orderID)
	if err != nil {
		return nil, err
	}
	lines, err := pickLines(o.Lines, rem, req.Lines, func(l *Line, src uuid.UUID) { l.OrderLineID = &src; l.QuoteLineID = nil })
	if err != nil {
		return nil, err
	}
	if req.Date.IsZero() {
		req.Date = datex.Of(today())
	}
	inv := &Invoice{Doc: baseDoc(o.Doc, req.Date), OrderID: &o.ID, Draft: req.Draft}
	if len(lines) != len(o.Lines) || !lines[0].Qty.Equal(o.Lines[0].Qty) {
		inv.Discount.Amount = money.Zero
	}
	inv.Lines = lines
	if err := SaveInvoice(ctx, q, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

func (h *handlers) orderToDelivery(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	req, err := decodeConvert(r)
	if err != nil {
		return err
	}
	var dl *Delivery
	if err := h.tx(r, func(tx pgx.Tx) error { dl, err = OrderToDelivery(r.Context(), tx, id, req); return err }); err != nil {
		return err
	}
	return h.respondDelivery(w, r, dl.ID, http.StatusCreated)
}

func (h *handlers) orderToInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	req, err := decodeConvert(r)
	if err != nil {
		return err
	}
	var inv *Invoice
	if err := h.tx(r, func(tx pgx.Tx) error { inv, err = OrderToInvoice(r.Context(), tx, id, req); return err }); err != nil {
		return err
	}
	return h.respondInvoice(w, r, inv.ID, http.StatusCreated)
}
