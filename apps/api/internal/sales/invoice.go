package sales

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

// Invoice is a sales invoice with the tax invoice (faktur pajak) fields the
// Coretax export needs.
type Invoice struct {
	Doc
	DueDate          datex.Date `json:"due_date"`
	PaymentTermsDays *int32     `json:"payment_terms_days"`
	OrderID          *uuid.UUID `json:"order_id"`
	DeliveryID       *uuid.UUID `json:"delivery_id"`
	// Draft (request only, on create): save without posting.
	Draft bool `json:"draft,omitempty"`

	FakturNumber      string     `json:"faktur_number"`
	FakturDate        datex.Date `json:"faktur_date"`
	FakturStatus      string     `json:"faktur_status"` // none, draft, uploaded, approved, replaced, cancelled
	ReplacesInvoiceID *uuid.UUID `json:"replaces_invoice_id"`

	BuyerName        string `json:"buyer_name"`
	BuyerTaxIDType   string `json:"buyer_tax_id_type"`
	BuyerTaxIDNumber string `json:"buyer_tax_id_number"`
	BuyerNITKU       string `json:"buyer_nitku"`
	BuyerAddress     string `json:"buyer_address"`
	BuyerEmail       string `json:"buyer_email"`

	State         string     `json:"state"`  // draft, posted, void
	Status        string     `json:"status"` // draft, unpaid, partial, overdue, awaiting_bank, paid, void
	PaidAmount    money.D    `json:"paid_amount"`
	Balance       money.D    `json:"balance"`
	PublicURL     string     `json:"public_url,omitempty"`
	FirstViewedAt *time.Time `json:"first_viewed_at"`
	LastSentAt    *time.Time `json:"last_sent_at"`
	// Settlements are the payments, applied down payments, returns and
	// pending claims on this invoice (GET /invoices/{id} only).
	Settlements []Settlement `json:"settlements,omitempty"`
	// Emails about the invoice (GET /invoices/{id} only).
	Emails []InvoiceEmail `json:"emails,omitempty"`

	shareToken string
}

// statusExpr computes an invoice's status for alias h.
const statusExpr = `CASE WHEN h.state = 'draft' THEN 'draft' WHEN h.state = 'void' THEN 'void'
	WHEN h.paid_amount >= h.total THEN 'paid'
	WHEN EXISTS (SELECT 1 FROM payment_claims pc WHERE pc.invoice_id = h.id AND pc.status = 'pending') THEN 'awaiting_bank'
	WHEN h.due_date < (now() AT TIME ZONE 'Asia/Jakarta')::date THEN 'overdue'
	WHEN h.paid_amount > 0 THEN 'partial' ELSE 'unpaid' END`

var fakturStatuses = map[string]bool{"none": true, "draft": true, "uploaded": true, "approved": true, "replaced": true, "cancelled": true}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// SaveInvoice creates (inv.ID == Nil) or edits an invoice. A posted invoice
// issues stock for stocked lines that did not come from a delivery and posts
// its journal; an edit reverses both and posts again (ledger.Repost).
func SaveInvoice(ctx context.Context, q dbx.Querier, inv *Invoice) error {
	f := map[string]string{}
	inv.validateHeader(f)
	if inv.FakturStatus == "" {
		inv.FakturStatus = "none"
	}
	if !fakturStatuses[inv.FakturStatus] {
		f["faktur_status"] = "invalid"
	}
	if inv.PaymentTermsDays != nil && *inv.PaymentTermsDays < 0 {
		f["payment_terms_days"] = "negative"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, inv.Date.Time); err != nil {
		return err
	}
	if !inv.Draft {
		if err := vat.CheckOpen(ctx, q, inv.Date.Time); err != nil {
			return err
		}
	}
	if err := inv.loadContact(ctx, q); err != nil {
		return err
	}
	if err := checkRefs(ctx, q, inv.SalespersonID, inv.WarehouseID); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	// Lines from a delivery keep the delivery's item and unit.
	for i := range inv.Lines {
		l := &inv.Lines[i]
		if l.DeliveryLineID != nil {
			dl, _, err := readLine(ctx, q, tDeliveryLines, *l.DeliveryLineID)
			if err != nil {
				return httpjson.Invalid(map[string]string{fmt.Sprintf("lines.%d.delivery_line_id", i): "not_found"})
			}
			l.ItemID, l.UnitID, l.OrderLineID, l.WarehouseID = dl.ItemID, dl.UnitID, dl.OrderLineID, dl.WarehouseID
		}
	}
	if err := inv.compute(ctx, q); err != nil {
		return err
	}
	if err := linkedRemaining(inv.Lines, func(l Line) *uuid.UUID { return l.DeliveryLineID }, func(src uuid.UUID) (money.D, error) {
		dl, _, err := readLine(ctx, q, tDeliveryLines, src)
		if err != nil {
			return money.Zero, err
		}
		used, err := deliveryInvoiced.usedOne(ctx, q, src, inv.ID)
		return dl.Qty.Sub(used), err
	}); err != nil {
		return err
	}
	direct := func(l Line) *uuid.UUID {
		if l.DeliveryLineID != nil {
			return nil
		}
		return l.OrderLineID
	}
	if err := linkedRemaining(inv.Lines, direct, func(src uuid.UUID) (money.D, error) {
		ol, _, err := readLine(ctx, q, tOrderLines, src)
		if err != nil {
			return money.Zero, httpjson.Invalid(map[string]string{"order_line_id": "not_found"})
		}
		return orderUnshipped(ctx, q, ol, inv.ID)
	}); err != nil {
		return err
	}
	c := inv.contact
	if inv.PaymentTermsDays == nil {
		t := c.PaymentTermsDays
		inv.PaymentTermsDays = &t
	}
	if inv.DueDate.IsZero() {
		inv.DueDate = datex.Of(inv.Date.AddDate(0, 0, int(*inv.PaymentTermsDays)))
	}
	if inv.DueDate.Before(inv.Date.Time) {
		return httpjson.Invalid(map[string]string{"due_date": "before_date"})
	}
	inv.BuyerName = c.TaxpayerName
	if inv.BuyerName == "" {
		inv.BuyerName = c.Name
	}
	inv.BuyerTaxIDType, inv.BuyerTaxIDNumber, inv.BuyerNITKU = c.TaxIDType, c.TaxIDNumber, c.Nitku
	inv.BuyerAddress = c.TaxAddress
	if c.TaxAddressSame || inv.BuyerAddress == "" {
		inv.BuyerAddress = strings.TrimSpace(c.BillingAddress + " " + c.BillingCity + " " + c.BillingPostalCode)
	}
	if len(c.Emails) > 0 {
		inv.BuyerEmail = c.Emails[0]
	}

	action := "create"
	if inv.ID == uuid.Nil {
		n, err := invoiceNumber(ctx, q, b.ID, inv.Number, inv.Date.Time)
		if err != nil {
			return err
		}
		inv.Number, inv.State = n, "posted"
		if inv.Draft {
			inv.State = "draft"
		}
	} else {
		action = "update"
		var err error
		if inv.Number, _, inv.State, err = lockOld(ctx, q, "sales_invoices", inv.ID); err != nil {
			return err
		}
		var paid money.D
		var returns bool
		if err := q.QueryRow(ctx, `SELECT paid_amount, EXISTS (SELECT 1 FROM sales_returns WHERE invoice_id = $2 AND state = 'posted')
			FROM sales_invoices WHERE business_id = $1 AND id = $2`, b.ID, inv.ID).Scan(&paid, &returns); err != nil {
			return err
		}
		if returns {
			return httpjson.Conflict("has_returns", "this invoice has returns; void them before editing")
		}
		if inv.Total.LessThan(paid) {
			return httpjson.Conflict("total_below_paid", "the new total is less than what was already received")
		}
		old, err := readLines(ctx, q, tInvoiceLines, inv.ID)
		if err != nil {
			return err
		}
		if err := checkEditKeepsLinks(ctx, q, []consumption{invoiceReturned}, old, inv.Lines); err != nil {
			return err
		}
		if inv.State == "posted" {
			if err := inventory.ReverseSource(ctx, q, SourceInvoice, inv.ID); err != nil {
				return err
			}
		}
	}
	cols := append([]string{"number", "date", "due_date", "payment_terms_days", "order_id", "delivery_id", "state",
		"faktur_number", "faktur_date", "faktur_status", "replaces_invoice_id",
		"buyer_name", "buyer_tax_id_type", "buyer_tax_id_number", "buyer_nitku", "buyer_address", "buyer_email"}, pricedCols...)
	vals := append([]any{inv.Number, inv.Date.Time, inv.DueDate.Time, *inv.PaymentTermsDays, inv.OrderID, inv.DeliveryID, inv.State,
		strings.TrimSpace(inv.FakturNumber), inv.FakturDate.Ptr(), inv.FakturStatus, inv.ReplacesInvoiceID,
		inv.BuyerName, inv.BuyerTaxIDType, inv.BuyerTaxIDNumber, inv.BuyerNITKU, inv.BuyerAddress, inv.BuyerEmail}, inv.pricedVals()...)
	if err := upsertRow(ctx, q, "sales_invoices", &inv.ID, cols, vals); err != nil {
		return err
	}
	if inv.State == "posted" {
		if err := postInvoice(ctx, q, inv); err != nil {
			return err
		}
	}
	if err := writeLines(ctx, q, tInvoiceLines, inv.ID, inv.Lines); err != nil {
		return err
	}
	if err := refreshPaid(ctx, q, inv.ID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: "sales_invoice", EntityID: inv.ID,
		Summary: inv.Number + " " + inv.ContactName + " Rp" + inv.Total.StringFixed(0)})
}

// postInvoice issues stock and (re)posts the invoice journal. Line costs are
// set on inv.Lines; the caller writes the lines.
func postInvoice(ctx context.Context, q dbx.Querier, inv *Invoice) error {
	desc := inv.Number + " " + inv.ContactName
	cid := inv.ContactID
	ar, err := arAccount(ctx, q, inv.contact.ArAccountID)
	if err != nil {
		return err
	}
	lines := []ledger.Line{ledger.Dr(ar, inv.Total, desc).WithContact(&cid)}
	// Tax accounts.
	var taxIDs []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, l := range inv.Lines {
		for _, t := range l.Taxes {
			if !t.IsWithholding && t.TaxID != uuid.Nil && !seen[t.TaxID] {
				seen[t.TaxID] = true
				taxIDs = append(taxIDs, t.TaxID)
			}
		}
	}
	taxRows, err := tax.Load(ctx, q, taxIDs, time.Time{}, "tax_ids")
	if err != nil {
		return err
	}
	notCollected := inv.TransactionCode == "07" || inv.TransactionCode == "08"
	discount := money.Zero
	for i := range inv.Lines {
		l := &inv.Lines[i]
		if l.ItemID != nil && l.item == nil {
			it, err := items.Get(ctx, q, *l.ItemID)
			if err != nil {
				return err
			}
			l.item = &it
		}
		acct, err := revenueAccount(ctx, q, l)
		if err != nil {
			return err
		}
		excl := exclusiveBeforeDocDiscount(*l, inv.inclusive())
		discount = discount.Add(excl.Sub(l.DPP))
		lines = append(lines, ledger.Cr(acct, excl, desc))
		for _, t := range l.Taxes {
			if t.IsWithholding || t.Amount.IsZero() {
				continue
			}
			if t.Kind == tax.KindPPN && notCollected {
				continue
			}
			acct, err := tax.SalesAccount(ctx, q, taxRows[t.TaxID])
			if err != nil {
				return err
			}
			lines = append(lines, ledger.Cr(acct, t.Amount, desc+" "+t.Code))
		}
		if l.DeliveryLineID == nil {
			gl, err := issueLine(ctx, q, l, inv.WarehouseID, inv.Date.Time, inventory.Source{SourceType: SourceInvoice, SourceID: inv.ID, SourceNumber: inv.Number}, desc)
			if err != nil {
				return err
			}
			lines = append(lines, gl...)
		}
	}
	if discount.IsPositive() {
		acct, err := ledger.Mapped(ctx, q, "sales_discount")
		if err != nil {
			return err
		}
		lines = append(lines, ledger.Dr(acct, discount, desc))
	}
	_, err = ledger.Repost(ctx, q, ledger.Entry{Date: inv.Date.Time, SourceType: SourceInvoice, SourceID: &inv.ID, SourceNumber: inv.Number,
		Memo: "Faktur penjualan " + inv.Number, Lines: lines})
	return err
}

// exclusiveBeforeDocDiscount is a line's revenue excluding tax and before the
// document discount. It never goes below the DPP, so revenue minus the
// discount equals the DPP and the invoice entry balances.
func exclusiveBeforeDocDiscount(l Line, inclusive bool) money.D {
	var excl money.D
	if !inclusive {
		excl = l.DPP.Add(l.DocDiscount)
	} else if l.Net.IsPositive() {
		after := l.Gross.Sub(l.LineDiscount)
		excl = money.Round2(after.Mul(l.DPP).Div(l.Net))
	}
	if excl.LessThan(l.DPP) {
		excl = l.DPP
	}
	return excl
}

func arAccount(ctx context.Context, q dbx.Querier, override *uuid.UUID) (uuid.UUID, error) {
	if override != nil {
		return *override, nil
	}
	return ledger.Mapped(ctx, q, "ar")
}

func revenueAccount(ctx context.Context, q dbx.Querier, l *Line) (uuid.UUID, error) {
	if l.AccountID != nil {
		return *l.AccountID, nil
	}
	if l.item != nil {
		return items.IncomeAccount(ctx, q, *l.item)
	}
	return ledger.Mapped(ctx, q, "sales_revenue")
}

// refreshPaid recomputes an invoice's paid_amount from sales_invoice_credits.
func refreshPaid(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE sales_invoices SET paid_amount = COALESCE((SELECT sum(amount) FROM sales_invoice_credits WHERE invoice_id = $2), 0)
		WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id)
	return err
}

func ensureToken(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE sales_invoices SET share_token = $3 WHERE business_id = $1 AND id = $2 AND share_token IS NULL AND state = 'posted'`,
		tenancy.From(ctx).ID, id, newToken())
	return err
}

// GetInvoice loads an invoice with lines, status and balance.
func GetInvoice(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Invoice, error) {
	x := &Invoice{}
	var s pricedScan
	var fd *time.Time
	var token *string
	dest := append([]any{&x.ID, &x.Number, &x.Date.Time, &x.ContactName, &x.DueDate.Time, &x.PaymentTermsDays, &x.OrderID, &x.DeliveryID, &x.State,
		&x.FakturNumber, &fd, &x.FakturStatus, &x.ReplacesInvoiceID, &x.BuyerName, &x.BuyerTaxIDType, &x.BuyerTaxIDNumber, &x.BuyerNITKU,
		&x.BuyerAddress, &x.BuyerEmail, &x.PaidAmount, &token, &x.FirstViewedAt, &x.LastSentAt, &x.Status}, x.pricedDest(&s)...)
	err := q.QueryRow(ctx, `SELECT `+pricedSelect("h.due_date", "h.payment_terms_days", "h.order_id", "h.delivery_id", "h.state",
		"h.faktur_number", "h.faktur_date", "h.faktur_status", "h.replaces_invoice_id", "h.buyer_name", "h.buyer_tax_id_type", "h.buyer_tax_id_number",
		"h.buyer_nitku", "h.buyer_address", "h.buyer_email", "h.paid_amount", "h.share_token", "h.first_viewed_at", "h.last_sent_at", statusExpr)+`
		FROM sales_invoices h JOIN contacts c ON c.id = h.contact_id WHERE h.business_id = $1 AND h.id = $2`, tenancy.From(ctx).ID, id).Scan(dest...)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.finishScan(s)
	if fd != nil {
		x.FakturDate = datex.Of(*fd)
	}
	if token != nil {
		x.shareToken = *token
	}
	x.Balance = x.Total.Sub(x.PaidAmount)
	if x.Lines, err = readLines(ctx, q, tInvoiceLines, id); err != nil {
		return nil, err
	}
	return x, nil
}

// PostDraft posts a draft invoice.
func PostDraft(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	inv, err := GetInvoice(ctx, q, id)
	if err != nil {
		return err
	}
	if inv.State != "draft" {
		return httpjson.Conflict("not_draft", "only a draft invoice can be posted")
	}
	if err := vat.CheckOpen(ctx, q, inv.Date.Time); err != nil {
		return err
	}
	if _, _, _, err := lockOld(ctx, q, "sales_invoices", id); err != nil {
		return err
	}
	if err := inv.loadContact(ctx, q); err != nil {
		return err
	}
	if _, err := prepareLines(ctx, q, inv.Lines, inv.Date.Time); err != nil {
		return err
	}
	inv.State = "posted"
	if _, err := q.Exec(ctx, `UPDATE sales_invoices SET state = 'posted', updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id); err != nil {
		return err
	}
	if err := postInvoice(ctx, q, inv); err != nil {
		return err
	}
	if err := writeLines(ctx, q, tInvoiceLines, id, inv.Lines); err != nil {
		return err
	}
	if err := ensureToken(ctx, q, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "post", Entity: "sales_invoice", EntityID: id, Summary: inv.Number})
}

// VoidInvoice reverses an invoice's journal and stock. It is refused while
// payments, applied down payments or returns exist.
func VoidInvoice(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	number, _, state, err := lockOld(ctx, q, "sales_invoices", id)
	if err != nil {
		return err
	}
	var credits bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sales_invoice_credits WHERE invoice_id = $1)
		OR EXISTS (SELECT 1 FROM sales_returns WHERE invoice_id = $1 AND state = 'posted')`, id).Scan(&credits); err != nil {
		return err
	}
	if credits {
		return httpjson.Conflict("has_payments", "this invoice has payments, down payments or returns; void them first")
	}
	if state == "posted" {
		if err := inventory.ReverseSource(ctx, q, SourceInvoice, id); err != nil {
			return err
		}
		if err := ledger.ReverseSource(ctx, q, SourceInvoice, id); err != nil {
			return err
		}
	}
	b := tenancy.From(ctx)
	if _, err := q.Exec(ctx, `UPDATE sales_invoices SET state = 'void', updated_at = now() WHERE business_id = $1 AND id = $2`, b.ID, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE payment_claims SET status = 'rejected', reject_reason = 'invoice void', reviewed_at = now() WHERE business_id = $1 AND invoice_id = $2 AND status = 'pending'`, b.ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "sales_invoice", EntityID: id, Summary: number})
}

// ---- handlers ----

func (h *handlers) publicURL(token string) string {
	if token == "" {
		return ""
	}
	return strings.TrimRight(h.d.Cfg.AppBaseURL, "/") + "/i/" + token
}

func (h *handlers) respondInvoice(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) error {
	x, err := GetInvoice(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	x.PublicURL = h.publicURL(x.shareToken)
	if x.Settlements, err = InvoiceSettlements(r.Context(), h.d.Pool, id); err != nil {
		return err
	}
	if x.Emails, err = InvoiceEmails(r.Context(), h.d.Pool, id); err != nil {
		return err
	}
	httpjson.Write(w, status, x)
	return nil
}

// InvoiceRow is an invoice in a list.
type InvoiceRow struct {
	ID           uuid.UUID  `json:"id"`
	Number       string     `json:"number"`
	Date         datex.Date `json:"date"`
	DueDate      datex.Date `json:"due_date"`
	ContactID    uuid.UUID  `json:"contact_id"`
	ContactName  string     `json:"contact_name"`
	Reference    string     `json:"reference"`
	DPP          money.D    `json:"dpp"`
	PPN          money.D    `json:"ppn"`
	Total        money.D    `json:"total"`
	PaidAmount   money.D    `json:"paid_amount"`
	Balance      money.D    `json:"balance"`
	State        string     `json:"state"`
	Status       string     `json:"status"`
	FakturNumber string     `json:"faktur_number"`
}

// ListInvoices lists invoices with the common filters plus status and overdue.
func ListInvoices(ctx context.Context, q dbx.Querier, p listParams) ([]InvoiceRow, error) {
	args := []any{tenancy.From(ctx).ID}
	where := p.where("h", &args)
	if p.status != "" {
		args = append(args, p.status)
		where += fmt.Sprintf(" AND (%s) = $%d", statusExpr, len(args))
	}
	if p.overdue {
		where += " AND h.state = 'posted' AND h.paid_amount < h.total AND h.due_date < (now() AT TIME ZONE 'Asia/Jakarta')::date"
	}
	args = append(args, p.limit, p.offset)
	rows, err := q.Query(ctx, fmt.Sprintf(`
		SELECT h.id, h.number, h.date, h.due_date, h.contact_id, c.name, h.reference, h.dpp, h.ppn, h.total, h.paid_amount, h.state, (%s), h.faktur_number
		FROM sales_invoices h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1%s ORDER BY h.date DESC, h.number DESC LIMIT $%d OFFSET $%d`, statusExpr, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InvoiceRow{}
	for rows.Next() {
		var x InvoiceRow
		if err := rows.Scan(&x.ID, &x.Number, &x.Date.Time, &x.DueDate.Time, &x.ContactID, &x.ContactName, &x.Reference, &x.DPP, &x.PPN, &x.Total, &x.PaidAmount, &x.State, &x.Status, &x.FakturNumber); err != nil {
			return nil, err
		}
		x.Balance = x.Total.Sub(x.PaidAmount)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (h *handlers) listInvoices(w http.ResponseWriter, r *http.Request) error {
	p, err := parseList(r)
	if err != nil {
		return err
	}
	out, err := ListInvoices(r.Context(), h.d.Pool, p)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) saveInvoiceTx(r *http.Request, inv *Invoice) error {
	return h.tx(r, func(tx pgx.Tx) error {
		if err := SaveInvoice(r.Context(), tx, inv); err != nil {
			return err
		}
		return ensureToken(r.Context(), tx, inv.ID)
	})
}

func (h *handlers) createInvoice(w http.ResponseWriter, r *http.Request) error {
	var x Invoice
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = uuid.Nil
	if err := h.saveInvoiceTx(r, &x); err != nil {
		return err
	}
	return h.respondInvoice(w, r, x.ID, http.StatusCreated)
}

func (h *handlers) getInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.respondInvoice(w, r, id, http.StatusOK)
}

func (h *handlers) updateInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var x Invoice
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	x.ID = id
	if err := h.saveInvoiceTx(r, &x); err != nil {
		return err
	}
	return h.respondInvoice(w, r, id, http.StatusOK)
}

// setFaktur records the tax invoice number (NSFP) Coretax issued, its date
// and status. Amounts do not change, so it works in a reported VAT period.
func (h *handlers) setFaktur(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in vat.FakturInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return vat.SetFaktur(r.Context(), tx, id, in) }); err != nil {
		return err
	}
	return h.respondInvoice(w, r, id, http.StatusOK)
}

func (h *handlers) postDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return PostDraft(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.respondInvoice(w, r, id, http.StatusOK)
}

func (h *handlers) deleteDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = h.tx(r, func(tx pgx.Tx) error {
		number, _, state, err := lockOld(r.Context(), tx, "sales_invoices", id)
		if err != nil {
			return err
		}
		if state != "draft" {
			return httpjson.Conflict("not_draft", "only a draft invoice can be deleted; void a posted invoice instead")
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM sales_invoices WHERE business_id = $1 AND id = $2`, tenancy.From(r.Context()).ID, id); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "delete", Entity: "sales_invoice", EntityID: id, Summary: number})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *handlers) voidInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidInvoice(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.respondInvoice(w, r, id, http.StatusOK)
}

func (h *handlers) shareInvoice(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	inv, err := GetInvoice(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	if inv.State != "posted" {
		return httpjson.Conflict("not_posted", "only a posted invoice can be shared")
	}
	if err := ensureToken(r.Context(), h.d.Pool, id); err != nil {
		return err
	}
	inv, err = GetInvoice(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]string{"public_url": h.publicURL(inv.shareToken), "token": inv.shareToken})
	return nil
}

// invoiceNumber is the number of a new invoice: the one given (an import
// keeping its source numbers, or an agent entering an opening invoice), or
// the next in the sequence. A given number must be free; a sequence number
// already used by a given one is skipped.
func invoiceNumber(ctx context.Context, q dbx.Querier, biz uuid.UUID, given string, date time.Time) (string, error) {
	taken := func(n string) (bool, error) {
		var t bool
		err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sales_invoices WHERE business_id = $1 AND number = $2)`, biz, n).Scan(&t)
		return t, err
	}
	if given = strings.TrimSpace(given); given != "" {
		if len(given) > 40 {
			return "", httpjson.Invalid(map[string]string{"number": "too_long"})
		}
		t, err := taken(given)
		if err != nil {
			return "", err
		}
		if t {
			return "", httpjson.Invalid(map[string]string{"number": "number_taken"})
		}
		return given, nil
	}
	for range 50 {
		n, err := numbering.Next(ctx, q, biz, "sales_invoice", date)
		if err != nil {
			return "", err
		}
		if t, err := taken(n); err != nil || !t {
			return n, err
		}
	}
	return "", fmt.Errorf("sales: no free invoice number")
}
