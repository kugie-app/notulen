package purchases

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/emailx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	email.Templates["purchase_order"] = map[string]email.Template{
		"id": {Subject: "Pesanan pembelian {{.Number}} dari {{.Business}}",
			Body: `<p>Yth. {{.Supplier}},</p><p>Terlampir pesanan pembelian <b>{{.Number}}</b> sebesar <b>Rp{{.Total}}</b>.</p>{{if .Message}}<p>{{.Message}}</p>{{end}}<p>Terima kasih,<br>{{.Business}}</p>`,
			Text: "Yth. {{.Supplier}},\n\nTerlampir pesanan pembelian {{.Number}} sebesar Rp{{.Total}}.\n{{if .Message}}\n{{.Message}}\n{{end}}\nTerima kasih,\n{{.Business}}"},
		"en": {Subject: "Purchase order {{.Number}} from {{.Business}}",
			Body: `<p>Dear {{.Supplier}},</p><p>Please find attached purchase order <b>{{.Number}}</b> for <b>Rp{{.Total}}</b>.</p>{{if .Message}}<p>{{.Message}}</p>{{end}}<p>Thank you,<br>{{.Business}}</p>`,
			Text: "Dear {{.Supplier}},\n\nPlease find attached purchase order {{.Number}} for Rp{{.Total}}.\n{{if .Message}}\n{{.Message}}\n{{end}}\nThank you,\n{{.Business}}"},
	}
}

type handlers struct{ d *app.Deps }

// Mount adds the purchase documents, their PDFs and the purchase reports.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModPurchases, tenancy.View)
	create := tenancy.Require(tenancy.ModPurchases, tenancy.Create)
	edit := tenancy.Require(tenancy.ModPurchases, tenancy.Edit)
	del := tenancy.Require(tenancy.ModPurchases, tenancy.Delete)
	rep := tenancy.Require(tenancy.ModReports, tenancy.View)

	r.With(view).Method("GET", "/purchase-orders", httpjson.Handler(h.list("purchase_orders")))
	r.With(create).Method("POST", "/purchase-orders", httpjson.Handler(h.saveOrder(false)))
	r.With(view).Method("GET", "/purchase-orders/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetOrder(ctx, q, id) })))
	r.With(edit).Method("PUT", "/purchase-orders/{id}", httpjson.Handler(h.saveOrder(true)))
	r.With(edit).Method("POST", "/purchase-orders/{id}/close", httpjson.Handler(h.orderStatus("close")))
	r.With(edit).Method("POST", "/purchase-orders/{id}/reopen", httpjson.Handler(h.orderStatus("reopen")))
	r.With(del).Method("POST", "/purchase-orders/{id}/void", httpjson.Handler(h.orderStatus("void")))
	r.With(view).Method("GET", "/purchase-orders/{id}/pdf", httpjson.Handler(h.orderPDF))
	r.With(edit).Method("POST", "/purchase-orders/{id}/email", httpjson.Handler(h.emailOrder))

	r.With(view).Method("GET", "/goods-receipts", httpjson.Handler(h.list("goods_receipts")))
	r.With(create).Method("POST", "/goods-receipts", httpjson.Handler(h.saveReceipt(false)))
	r.With(view).Method("GET", "/goods-receipts/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetReceipt(ctx, q, id) })))
	r.With(edit).Method("PUT", "/goods-receipts/{id}", httpjson.Handler(h.saveReceipt(true)))
	r.With(del).Method("POST", "/goods-receipts/{id}/void", httpjson.Handler(h.void(VoidReceipt)))

	r.With(view).Method("GET", "/purchase-bills", httpjson.Handler(h.list("purchase_bills")))
	r.With(create).Method("POST", "/purchase-bills", httpjson.Handler(h.saveBill(false)))
	r.With(view).Method("GET", "/purchase-bills/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetBill(ctx, q, id) })))
	r.With(edit).Method("PUT", "/purchase-bills/{id}", httpjson.Handler(h.saveBill(true)))
	r.With(del).Method("POST", "/purchase-bills/{id}/void", httpjson.Handler(h.void(VoidBill)))

	r.With(view).Method("GET", "/purchase-withholdings", httpjson.Handler(h.listWithholdings))
	r.With(edit).Method("PUT", "/purchase-withholdings/{id}", httpjson.Handler(h.setSlip))

	r.With(view).Method("GET", "/purchase-payments", httpjson.Handler(h.list("purchase_payments")))
	r.With(create).Method("POST", "/purchase-payments", httpjson.Handler(h.savePayment(false)))
	r.With(view).Method("GET", "/purchase-payments/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetPayment(ctx, q, id) })))
	r.With(edit).Method("PUT", "/purchase-payments/{id}", httpjson.Handler(h.savePayment(true)))
	r.With(del).Method("POST", "/purchase-payments/{id}/void", httpjson.Handler(h.void(VoidPayment)))
	r.With(edit).Method("POST", "/purchase-payments/{id}/clear-giro", httpjson.Handler(h.clearGiro(false)))
	r.With(edit).Method("POST", "/purchase-payments/{id}/unclear-giro", httpjson.Handler(h.clearGiro(true)))
	r.With(view).Method("GET", "/purchase-payments/{id}/pdf", httpjson.Handler(h.voucherPDF))

	r.With(view).Method("GET", "/purchase-deposits", httpjson.Handler(h.list("purchase_deposits")))
	r.With(create).Method("POST", "/purchase-deposits", httpjson.Handler(h.createDeposit))
	r.With(view).Method("GET", "/purchase-deposits/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetDeposit(ctx, q, id) })))
	r.With(del).Method("POST", "/purchase-deposits/{id}/void", httpjson.Handler(h.void(VoidDeposit)))
	r.With(edit).Method("POST", "/purchase-deposits/{id}/apply", httpjson.Handler(h.applyDeposit))
	r.With(edit).Method("DELETE", "/purchase-deposit-applications/{id}", httpjson.Handler(h.void(RemoveDepositApplication)))

	r.With(view).Method("GET", "/purchase-returns", httpjson.Handler(h.list("purchase_returns")))
	r.With(create).Method("POST", "/purchase-returns", httpjson.Handler(h.createReturn))
	r.With(view).Method("GET", "/purchase-returns/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetReturn(ctx, q, id) })))
	r.With(del).Method("POST", "/purchase-returns/{id}/void", httpjson.Handler(h.void(VoidReturn)))

	r.With(view).Method("GET", "/invoice-exchanges", httpjson.Handler(h.list("invoice_exchanges")))
	r.With(create).Method("POST", "/invoice-exchanges", httpjson.Handler(h.saveExchange(false)))
	r.With(view).Method("GET", "/invoice-exchanges/{id}", httpjson.Handler(h.get(func(ctx context.Context, q dbx.Querier, id uuid.UUID) (any, error) { return GetExchange(ctx, q, id) })))
	r.With(edit).Method("PUT", "/invoice-exchanges/{id}", httpjson.Handler(h.saveExchange(true)))
	r.With(edit).Method("POST", "/invoice-exchanges/{id}/status", httpjson.Handler(h.exchangeStatus))
	r.With(del).Method("DELETE", "/invoice-exchanges/{id}", httpjson.Handler(h.void(DeleteExchange)))

	r.With(view).Method("GET", "/suppliers/{id}/statement", httpjson.Handler(h.statement))

	r.With(rep).Method("GET", "/purchase-reports/ap-ageing", httpjson.Handler(h.apAgeing))
	r.With(rep).Method("GET", "/purchase-reports/purchases-by-supplier", httpjson.Handler(h.periodReport(PurchasesBySupplier)))
	r.With(rep).Method("GET", "/purchase-reports/purchases-by-item", httpjson.Handler(h.periodReport(PurchasesByItem)))
	r.With(rep).Method("GET", "/purchase-reports/outstanding-orders", httpjson.Handler(h.outstandingOrders))
	r.With(rep).Method("GET", "/purchase-reports/grni", httpjson.Handler(h.grni))
	r.With(rep).Method("GET", "/purchase-reports/pph-withheld", httpjson.Handler(h.pphWithheld))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

func queryDate(r *http.Request, key string, def time.Time) (time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, httpjson.Invalid(map[string]string{key: "invalid_date"})
	}
	return t, nil
}

func today() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func monthRange(r *http.Request) (time.Time, time.Time, error) {
	t := today()
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	from, err := queryDate(r, "from", first)
	if err != nil {
		return from, from, err
	}
	to, err := queryDate(r, "to", first.AddDate(0, 1, -1))
	return from, to, err
}

func (h *handlers) list(table string) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		var f ListFilter
		var err error
		qs := r.URL.Query()
		if f.From, err = queryDate(r, "from", time.Time{}); err != nil {
			return err
		}
		if f.To, err = queryDate(r, "to", time.Time{}); err != nil {
			return err
		}
		if v := qs.Get("supplier_id"); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return httpjson.Invalid(map[string]string{"supplier_id": "invalid"})
			}
			f.SupplierID = &id
		}
		f.Status, f.Query, f.Unpaid = qs.Get("status"), strings.TrimSpace(qs.Get("q")), qs.Get("unpaid") == "true" || qs.Get("unpaid") == "1"
		out, err := List(r.Context(), h.d.Pool, table, f)
		if err != nil {
			return err
		}
		httpjson.OK(w, out)
		return nil
	}
}

func (h *handlers) get(fn func(context.Context, dbx.Querier, uuid.UUID) (any, error)) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		out, err := fn(r.Context(), h.d.Pool, id)
		if err != nil {
			return err
		}
		httpjson.OK(w, out)
		return nil
	}
}

func (h *handlers) void(fn func(context.Context, dbx.Querier, uuid.UUID) error) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return fn(r.Context(), tx, id) }); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	}
}

// save decodes v, sets its id from the URL on update, saves in a
// transaction and answers with the reloaded document.
func save[T any](h *handlers, w http.ResponseWriter, r *http.Request, update bool, setID func(*T, uuid.UUID), getID func(*T) uuid.UUID,
	saveFn func(context.Context, dbx.Querier, *T) error, load func(context.Context, dbx.Querier, uuid.UUID) (T, error)) error {
	var v T
	if err := httpjson.Decode(r, &v); err != nil {
		return err
	}
	id := uuid.Nil
	if update {
		var err error
		if id, err = idParam(r); err != nil {
			return err
		}
	}
	setID(&v, id)
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return saveFn(ctx, tx, &v) }); err != nil {
		return err
	}
	out, err := load(ctx, h.d.Pool, getID(&v))
	if err != nil {
		return err
	}
	if update {
		httpjson.OK(w, out)
	} else {
		httpjson.Created(w, out)
	}
	return nil
}

func (h *handlers) saveOrder(update bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return save(h, w, r, update, func(o *Order, id uuid.UUID) { o.ID = id }, func(o *Order) uuid.UUID { return o.ID }, SaveOrder, GetOrder)
	}
}

func (h *handlers) saveReceipt(update bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return save(h, w, r, update, func(o *Receipt, id uuid.UUID) { o.ID = id }, func(o *Receipt) uuid.UUID { return o.ID }, SaveReceipt, GetReceipt)
	}
}

func (h *handlers) saveBill(update bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return save(h, w, r, update, func(o *Bill, id uuid.UUID) { o.ID = id }, func(o *Bill) uuid.UUID { return o.ID }, SaveBill, GetBill)
	}
}

func (h *handlers) savePayment(update bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return save(h, w, r, update, func(o *Payment, id uuid.UUID) { o.ID = id }, func(o *Payment) uuid.UUID { return o.ID }, SavePayment, GetPayment)
	}
}

func (h *handlers) saveExchange(update bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return save(h, w, r, update, func(o *Exchange, id uuid.UUID) { o.ID = id }, func(o *Exchange) uuid.UUID { return o.ID }, SaveExchange, GetExchange)
	}
}

func (h *handlers) createDeposit(w http.ResponseWriter, r *http.Request) error {
	return save(h, w, r, false, func(o *Deposit, id uuid.UUID) { o.ID = id }, func(o *Deposit) uuid.UUID { return o.ID }, CreateDeposit, GetDeposit)
}

func (h *handlers) createReturn(w http.ResponseWriter, r *http.Request) error {
	return save(h, w, r, false, func(o *Return, id uuid.UUID) { o.ID = id }, func(o *Return) uuid.UUID { return o.ID }, CreateReturn, GetReturn)
}

func (h *handlers) orderStatus(action string) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		ctx := r.Context()
		if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return SetOrderStatus(ctx, tx, id, action) }); err != nil {
			return err
		}
		o, err := GetOrder(ctx, h.d.Pool, id)
		if err != nil {
			return err
		}
		httpjson.OK(w, o)
		return nil
	}
}

func (h *handlers) applyDeposit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		BillID uuid.UUID  `json:"bill_id"`
		Date   datex.Date `json:"date"`
		Amount money.D    `json:"amount"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var a DepositApplication
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		a, err = ApplyDeposit(ctx, tx, id, req.BillID, req.Date.Time, req.Amount)
		return err
	}); err != nil {
		return err
	}
	httpjson.Created(w, a)
	return nil
}

func (h *handlers) clearGiro(undo bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		var req struct {
			Date datex.Date `json:"date"`
		}
		if !undo {
			if err := httpjson.Decode(r, &req); err != nil {
				return err
			}
		}
		ctx := r.Context()
		if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return ClearGiro(ctx, tx, id, req.Date.Time, undo) }); err != nil {
			return err
		}
		p, err := GetPayment(ctx, h.d.Pool, id)
		if err != nil {
			return err
		}
		httpjson.OK(w, p)
		return nil
	}
}

func (h *handlers) exchangeStatus(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		Status             string     `json:"status"`
		PlannedPaymentDate datex.Date `json:"planned_payment_date"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return SetExchangeStatus(ctx, tx, id, req.Status, req.PlannedPaymentDate) }); err != nil {
		return err
	}
	e, err := GetExchange(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, e)
	return nil
}

func (h *handlers) listWithholdings(w http.ResponseWriter, r *http.Request) error {
	from, to, err := monthRange(r)
	if err != nil {
		return err
	}
	out, err := Withholdings(r.Context(), h.d.Pool, from, to, r.URL.Query().Get("object_code"))
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) setSlip(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		SlipNumber string     `json:"slip_number"`
		SlipDate   datex.Date `json:"slip_date"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		return SetWithholdingSlip(ctx, tx, id, strings.TrimSpace(req.SlipNumber), req.SlipDate)
	}); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func writePDF(w http.ResponseWriter, name string, b []byte) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, export.SafeFileName(name)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (h *handlers) orderPDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	b, o, err := OrderPDF(r.Context(), h.d.Pool, id, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	writePDF(w, strings.ReplaceAll(o.Number, "/", "-"), b)
	return nil
}

func (h *handlers) voucherPDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	b, p, err := PaymentVoucherPDF(r.Context(), h.d.Pool, id, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	writePDF(w, strings.ReplaceAll(p.Number, "/", "-"), b)
	return nil
}

// emailOrder sends the PO PDF to the supplier (or the given addresses)
// through the customer email cap.
func (h *handlers) emailOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		To      []string `json:"to"`
		CC      []string `json:"cc"`
		Message string   `json:"message"`
		Lang    string   `json:"lang"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	pdf, o, err := OrderPDF(ctx, h.d.Pool, id, req.Lang)
	if err != nil {
		return err
	}
	if o.Status == "void" {
		return errVoid
	}
	sup, err := supplier(ctx, h.d.Pool, o.SupplierID)
	if err != nil {
		return err
	}
	if len(req.To) == 0 {
		req.To = sup.Emails
	}
	if len(req.To) == 0 {
		return httpjson.Invalid(map[string]string{"to": "required"})
	}
	lang := langOf(ctx, req.Lang)
	rendered, err := email.Render("purchase_order", lang, map[string]any{"Number": o.Number, "Business": b.Name, "Supplier": sup.Name,
		"Total": export.FormatAmount(o.Total, 0, lang), "Message": req.Message}, app.Footer(b))
	if err != nil {
		return err
	}
	file := export.SafeFileName(strings.ReplaceAll(o.Number, "/", "-")) + ".pdf"
	msg := email.Message{To: req.To, CC: req.CC, Subject: rendered.Subject, HTML: rendered.HTML, Text: rendered.Text}
	var refs []jobs.AttachmentRef
	if h.d.Files != nil {
		key := fmt.Sprintf("businesses/%s/purchase-orders/%s/%s", b.ID, o.ID, file)
		if _, err := h.d.Files.Put(ctx, key, bytes.NewReader(pdf), int64(len(pdf)), "application/pdf"); err != nil {
			return err
		}
		refs = append(refs, jobs.AttachmentRef{Key: key, FileName: file, ContentType: "application/pdf"})
	} else {
		msg.Attachments = append(msg.Attachments, email.Attachment{FileName: file, ContentType: "application/pdf", Content: pdf})
	}
	var logID uuid.UUID
	if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		logID, err = emailx.SendCustomerEmail(ctx, tx, h.d, b, emailx.CustomerEmail{Kind: "purchase_order", Entity: SourceOrder, EntityID: &o.ID, Message: msg}, refs...)
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"ok": true, "email_log_id": logID})
	return nil
}

func (h *handlers) statement(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	from, to, err := monthRange(r)
	if err != nil {
		return err
	}
	rep, err := StatementReport(r.Context(), h.d.Pool, id, from, to, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

func (h *handlers) apAgeing(w http.ResponseWriter, r *http.Request) error {
	asOf, err := queryDate(r, "as_of", today())
	if err != nil {
		return err
	}
	detail := r.URL.Query().Get("detail") == "true" || r.URL.Query().Get("detail") == "1"
	rep, err := APAgeingReport(r.Context(), h.d.Pool, asOf, detail, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

func (h *handlers) periodReport(fn func(context.Context, dbx.Querier, time.Time, time.Time, string) (*export.Report, error)) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		from, to, err := monthRange(r)
		if err != nil {
			return err
		}
		rep, err := fn(r.Context(), h.d.Pool, from, to, r.URL.Query().Get("lang"))
		if err != nil {
			return err
		}
		return export.Respond(w, r, rep)
	}
}

func (h *handlers) outstandingOrders(w http.ResponseWriter, r *http.Request) error {
	rep, err := OutstandingOrders(r.Context(), h.d.Pool, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

func (h *handlers) grni(w http.ResponseWriter, r *http.Request) error {
	asOf, err := queryDate(r, "as_of", today())
	if err != nil {
		return err
	}
	rep, err := GRNIReport(r.Context(), h.d.Pool, asOf, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

func (h *handlers) pphWithheld(w http.ResponseWriter, r *http.Request) error {
	from, to, err := monthRange(r)
	if err != nil {
		return err
	}
	rep, err := WithholdingReport(r.Context(), h.d.Pool, from, to, r.URL.Query().Get("object_code"), r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}
