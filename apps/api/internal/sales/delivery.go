package sales

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Delivery is a delivery note (surat jalan). Saving it issues stock and
// posts Dr COGS / Cr inventory; the invoice made from it then posts revenue
// only.
type Delivery struct {
	ID              uuid.UUID  `json:"id"`
	Number          string     `json:"number"`
	Date            datex.Date `json:"date"`
	ContactID       uuid.UUID  `json:"contact_id"`
	ContactName     string     `json:"contact_name"`
	OrderID         *uuid.UUID `json:"order_id"`
	WarehouseID     *uuid.UUID `json:"warehouse_id"`
	Reference       string     `json:"reference"`
	Notes           string     `json:"notes"`
	ShippingAddress string     `json:"shipping_address"`
	Carrier         string     `json:"carrier"`
	TrackingNumber  string     `json:"tracking_number"`
	State           string     `json:"state"`  // posted, void
	Status          string     `json:"status"` // posted, partially_invoiced, invoiced, void
	Lines           []Line     `json:"lines"`
	// Progress is how much of each line was invoiced and what is left.
	Progress []LineRemaining `json:"progress"`
}

// warehouseFor picks the line's warehouse, else the document's, else the default.
func warehouseFor(ctx context.Context, q dbx.Querier, line, doc *uuid.UUID) (uuid.UUID, error) {
	if line != nil {
		return *line, nil
	}
	if doc != nil {
		return *doc, nil
	}
	return inventory.DefaultWarehouse(ctx, q)
}

// issueLine issues a stocked line's base quantity and returns Dr COGS / Cr
// inventory lines for its cost.
func issueLine(ctx context.Context, q dbx.Querier, l *Line, docWh *uuid.UUID, date time.Time, src inventory.Source, desc string) ([]ledger.Line, error) {
	if l.item == nil || !items.IsStocked(*l.item) {
		l.Cost = money.Zero
		return nil, nil
	}
	wh, err := warehouseFor(ctx, q, l.WarehouseID, docWh)
	if err != nil {
		return nil, err
	}
	l.WarehouseID = &wh
	id := l.ID
	src.SourceLineID = &id
	cost, err := inventory.Issue(ctx, q, inventory.IssueInput{ItemID: l.item.ID, WarehouseID: wh, Date: date, Qty: l.BaseQty, Source: src})
	if err != nil {
		return nil, err
	}
	l.Cost = cost
	cogs, err := items.COGSAccount(ctx, q, *l.item)
	if err != nil {
		return nil, err
	}
	inv, err := items.InventoryAccount(ctx, q, *l.item)
	if err != nil {
		return nil, err
	}
	return []ledger.Line{ledger.Dr(cogs, cost, desc), ledger.Cr(inv, cost, desc)}, nil
}

// SaveDelivery creates or replaces a delivery, issues its stock and posts COGS.
func SaveDelivery(ctx context.Context, q dbx.Querier, x *Delivery) error {
	f := map[string]string{}
	if x.Date.IsZero() {
		f["date"] = "required"
	}
	if x.ContactID == uuid.Nil {
		f["contact_id"] = "required"
	}
	if len(x.Lines) == 0 {
		f["lines"] = "required"
	}
	for i, l := range x.Lines {
		if !l.Qty.IsPositive() {
			f[fmt.Sprintf("lines.%d.qty", i)] = "must_be_positive"
		}
		if l.ItemID == nil && strings.TrimSpace(l.Description) == "" {
			f[fmt.Sprintf("lines.%d.description", i)] = "required"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, x.Date.Time); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	c, err := contacts.Get(ctx, q, b.ID, x.ContactID)
	if err != nil {
		return httpjson.Invalid(map[string]string{"contact_id": "not_found"})
	}
	x.ContactName = c.Name
	if x.ShippingAddress == "" {
		x.ShippingAddress = strings.TrimSpace(c.ShippingAddress + " " + c.ShippingCity)
	}
	if err := checkRefs(ctx, q, nil, x.WarehouseID); err != nil {
		return err
	}
	for i := range x.Lines {
		x.Lines[i].TaxIDs, x.Lines[i].TaxGroupID = []uuid.UUID{}, nil // a delivery carries no prices or tax
		x.Lines[i].UnitPrice, x.Lines[i].Discount.Amount, x.Lines[i].Discount.Percent = money.Zero, money.Zero, money.Zero
	}
	if _, err := prepareLines(ctx, q, x.Lines, time.Time{}); err != nil {
		return err
	}
	if err := linkedRemaining(x.Lines, func(l Line) *uuid.UUID { return l.OrderLineID }, func(src uuid.UUID) (money.D, error) {
		sl, _, err := readLine(ctx, q, tOrderLines, src)
		if err != nil {
			return money.Zero, httpjson.Invalid(map[string]string{"order_line_id": "not_found"})
		}
		return orderUnshipped(ctx, q, sl, x.ID)
	}); err != nil {
		return err
	}
	action := "create"
	if x.ID == uuid.Nil {
		if x.Number, err = numbering.Next(ctx, q, b.ID, "delivery", x.Date.Time); err != nil {
			return err
		}
	} else {
		action = "update"
		if x.Number, _, _, err = lockOld(ctx, q, "deliveries", x.ID); err != nil {
			return err
		}
		old, err := readLines(ctx, q, tDeliveryLines, x.ID)
		if err != nil {
			return err
		}
		if err := checkEditKeepsLinks(ctx, q, []consumption{deliveryInvoiced}, old, x.Lines); err != nil {
			return err
		}
		if err := inventory.ReverseSource(ctx, q, SourceDelivery, x.ID); err != nil {
			return err
		}
	}
	x.State = "posted"
	cols := []string{"number", "date", "contact_id", "order_id", "warehouse_id", "reference", "notes", "shipping_address", "carrier", "tracking_number", "state"}
	vals := []any{x.Number, x.Date.Time, x.ContactID, x.OrderID, x.WarehouseID, x.Reference, x.Notes, x.ShippingAddress, x.Carrier, x.TrackingNumber, x.State}
	if err := upsertRow(ctx, q, "deliveries", &x.ID, cols, vals); err != nil {
		return err
	}
	var gl []ledger.Line
	desc := x.Number + " " + x.ContactName
	for i := range x.Lines {
		lines, err := issueLine(ctx, q, &x.Lines[i], x.WarehouseID, x.Date.Time, inventory.Source{SourceType: SourceDelivery, SourceID: x.ID, SourceNumber: x.Number}, desc)
		if err != nil {
			return err
		}
		gl = append(gl, lines...)
	}
	if err := writeLines(ctx, q, tDeliveryLines, x.ID, x.Lines); err != nil {
		return err
	}
	if _, err := ledger.Repost(ctx, q, ledger.Entry{Date: x.Date.Time, SourceType: SourceDelivery, SourceID: &x.ID, SourceNumber: x.Number,
		Memo: "Surat jalan " + x.Number, Lines: gl}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: "delivery", EntityID: x.ID, Summary: x.Number})
}

// GetDelivery loads a delivery with its lines.
func GetDelivery(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Delivery, error) {
	x := &Delivery{}
	err := q.QueryRow(ctx, `
		SELECT h.id, h.number, h.date, h.contact_id, c.name, h.order_id, h.warehouse_id, h.reference, h.notes, h.shipping_address, h.carrier, h.tracking_number, h.state
		FROM deliveries h JOIN contacts c ON c.id = h.contact_id WHERE h.business_id = $1 AND h.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&x.ID, &x.Number, &x.Date.Time, &x.ContactID, &x.ContactName, &x.OrderID, &x.WarehouseID, &x.Reference, &x.Notes, &x.ShippingAddress, &x.Carrier, &x.TrackingNumber, &x.State)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if x.Lines, err = readLines(ctx, q, tDeliveryLines, id); err != nil {
		return nil, err
	}
	x.Status = x.State
	rem, err := deliveryRemaining(ctx, q, x.Lines, uuid.Nil)
	if err != nil {
		return nil, err
	}
	x.Progress = lineRemaining(x.Lines, rem)
	if x.State == "posted" {
		x.Status = progress("posted", x.Lines, rem, "invoiced")
	}
	return x, nil
}

func deliveryRemaining(ctx context.Context, q dbx.Querier, lines []Line, exclude uuid.UUID) (map[uuid.UUID]money.D, error) {
	ids := make([]uuid.UUID, len(lines))
	for i, l := range lines {
		ids[i] = l.ID
	}
	used, err := deliveryInvoiced.used(ctx, q, ids, exclude)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]money.D{}
	for _, l := range lines {
		out[l.ID] = l.Qty.Sub(used[l.ID])
	}
	return out, nil
}

// VoidDelivery puts the stock back and reverses COGS, unless it was invoiced.
func VoidDelivery(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	number, _, _, err := lockOld(ctx, q, "deliveries", id)
	if err != nil {
		return err
	}
	lines, err := readLines(ctx, q, tDeliveryLines, id)
	if err != nil {
		return err
	}
	if err := checkEditKeepsLinks(ctx, q, []consumption{deliveryInvoiced}, lines, nil); err != nil {
		return httpjson.Conflict("has_later_documents", "void the invoices made from this delivery first")
	}
	if err := inventory.ReverseSource(ctx, q, SourceDelivery, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceDelivery, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE deliveries SET state = 'void', updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "delivery", EntityID: id, Summary: number})
}

// DeliveryToInvoice invoices a delivery's uninvoiced quantities, taking
// prices, discounts and taxes from the order lines when there are any.
func DeliveryToInvoice(ctx context.Context, q dbx.Querier, id uuid.UUID, req ConvertRequest) (*Invoice, error) {
	dl, err := GetDelivery(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if dl.State != "posted" {
		return nil, httpjson.Conflict("document_void", "this delivery is void")
	}
	rem, err := deliveryRemaining(ctx, q, dl.Lines, uuid.Nil)
	if err != nil {
		return nil, err
	}
	// Priced source lines come from the order.
	src := make([]Line, len(dl.Lines))
	for i, l := range dl.Lines {
		src[i] = l
		if l.OrderLineID != nil {
			ol, _, err := readLine(ctx, q, tOrderLines, *l.OrderLineID)
			if err == nil {
				p := copyLine(ol, l.Qty)
				p.ID, p.Qty, p.UnitID, p.OrderLineID, p.WarehouseID = l.ID, l.Qty, l.UnitID, l.OrderLineID, l.WarehouseID
				src[i] = p
			}
		}
	}
	lines, err := pickLines(src, rem, req.Lines, func(l *Line, s uuid.UUID) { l.DeliveryLineID = &s; l.QuoteLineID = nil })
	if err != nil {
		return nil, err
	}
	if req.Date.IsZero() {
		req.Date = datex.Of(today())
	}
	inv := &Invoice{Doc: Doc{Date: req.Date, ContactID: dl.ContactID, Reference: dl.Reference, WarehouseID: dl.WarehouseID}, DeliveryID: &dl.ID, OrderID: dl.OrderID, Draft: req.Draft}
	if dl.OrderID != nil {
		if o, err := GetOrder(ctx, q, *dl.OrderID); err == nil {
			inv.Doc = baseDoc(o.Doc, req.Date)
			inv.Discount.Amount = money.Zero
			inv.WarehouseID = dl.WarehouseID
		}
	}
	inv.Lines = lines
	if err := SaveInvoice(ctx, q, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

// ---- handlers ----

func (h *handlers) respondDelivery(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) error {
	x, err := GetDelivery(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.Write(w, status, x)
	return nil
}

func (h *handlers) listDeliveries(w http.ResponseWriter, r *http.Request) error {
	p, err := parseList(r)
	if err != nil {
		return err
	}
	args := []any{tenancy.From(r.Context()).ID}
	where := p.where("h", &args)
	args = append(args, p.limit, p.offset)
	rows, err := h.d.Pool.Query(r.Context(), fmt.Sprintf(`
		SELECT h.id, h.number, h.date, h.contact_id, c.name, h.order_id, h.reference, h.state
		FROM deliveries h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1%s ORDER BY h.date DESC, h.number DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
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
		OrderID     *uuid.UUID `json:"order_id"`
		Reference   string     `json:"reference"`
		State       string     `json:"state"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Number, &x.Date.Time, &x.ContactID, &x.ContactName, &x.OrderID, &x.Reference, &x.State); err != nil {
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

func (h *handlers) createDelivery(w http.ResponseWriter, r *http.Request) error {
	var x Delivery
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = uuid.Nil
	if err := h.tx(r, func(tx pgx.Tx) error { return SaveDelivery(r.Context(), tx, &x) }); err != nil {
		return err
	}
	return h.respondDelivery(w, r, x.ID, http.StatusCreated)
}

func (h *handlers) getDelivery(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.respondDelivery(w, r, id, http.StatusOK)
}

func (h *handlers) updateDelivery(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var x Delivery
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = id
	if err := h.tx(r, func(tx pgx.Tx) error { return SaveDelivery(r.Context(), tx, &x) }); err != nil {
		return err
	}
	return h.respondDelivery(w, r, id, http.StatusOK)
}

func (h *handlers) voidDelivery(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidDelivery(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.respondDelivery(w, r, id, http.StatusOK)
}

func (h *handlers) deliveryToInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	req, err := decodeConvert(r)
	if err != nil {
		return err
	}
	var inv *Invoice
	if err := h.tx(r, func(tx pgx.Tx) error { inv, err = DeliveryToInvoice(r.Context(), tx, id, req); return err }); err != nil {
		return err
	}
	return h.respondInvoice(w, r, inv.ID, http.StatusCreated)
}
