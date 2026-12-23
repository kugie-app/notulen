// Package sales is the sales flow (PRO-2000) with the tax fields Coretax
// needs on sales invoices (PRO-1994):
//
//	quote -> order -> delivery (surat jalan) -> invoice -> payment
//
// Each step can be converted from the one before with partial quantities;
// the remaining quantity of a line is computed from the lines that link to
// it (quote_line_id, order_line_id, delivery_line_id, invoice_line_id) in
// documents that are not void. Invoices can also be created directly.
//
// Postings (source types in journal_entries):
//
//   - delivery: Dr COGS / Cr inventory at the issue cost of stocked items.
//   - sales_invoice: Dr AR (contact's override or mapping ar) = total;
//     Cr revenue per line (item income account) excluding tax and before the
//     document discount; Dr sales_discount for the document discount; Cr PPN
//     keluaran (tax.SalesAccount) unless the code is 07/08; Cr PPnBM. Stocked
//     items not delivered first are issued here with Dr COGS / Cr inventory.
//     Revenue per line is chosen so the entry always balances against the
//     truncated DPP of tax.Calculate.
//   - sales_payment: Dr cash/bank, Dr PPh prepaid (withheld by the customer),
//     Dr bank charges / Cr AR per invoice, Cr sales_deposit for overpayment.
//   - sales_deposit: Dr cash/bank / Cr sales_deposit.
//   - sales_deposit_application: Dr sales_deposit / Cr AR.
//   - sales_return: Dr sales_return (DPP), Dr PPN keluaran / Cr AR (up to the
//     invoice balance), the rest to a refund account or customer credit; and
//     Dr inventory / Cr COGS at the original issue cost for restocked goods.
//
// PPN on down payments is not handled yet: deposits are recorded without
// tax (see the package notes in AGENTS.md).
package sales

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Source types posted by this package.
const (
	SourceInvoice     = "sales_invoice"
	SourceDelivery    = "delivery"
	SourcePayment     = "sales_payment"
	SourceDeposit     = "sales_deposit"
	SourceApplication = "sales_deposit_application"
	SourceReturn      = "sales_return"
)

func init() {
	app.Register(app.Module{Name: "sales", Mount: Mount, Public: MountPublic})
	app.SyncTable("sales_invoices", "sales_orders", "sales_quotes", "deliveries", "sales_payments")
	for _, t := range []string{"sales_invoices", "sales_orders", "sales_quotes", "deliveries", "sales_payments"} {
		shapes.TableModule[t] = tenancy.ModSales
	}
	plans.SetPayingClients(PayingClients)
	app.OnWorker(func(d *app.Deps) {
		jobs.Register(&ReminderWorker{d: d})
		// Customers get these: in the morning, and never late at night.
		jobs.RegisterDaily(jobs.Daily{Hour: 8, Within: 12 * time.Hour, Args: func() river.JobArgs { return ReminderArgs{} }})
	})
}

type handlers struct{ d *app.Deps }

// Mount adds the /sales/... endpoints and GET /contacts/{id}/statement.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModSales, tenancy.View)
	create := tenancy.Require(tenancy.ModSales, tenancy.Create)
	edit := tenancy.Require(tenancy.ModSales, tenancy.Edit)
	del := tenancy.Require(tenancy.ModSales, tenancy.Delete)

	r.Route("/sales", func(r chi.Router) {
		r.With(view).Method("GET", "/quotes", httpjson.Handler(h.listQuotes))
		r.With(create).Method("POST", "/quotes", httpjson.Handler(h.createQuote))
		r.With(view).Method("GET", "/quotes/{id}", httpjson.Handler(h.getQuote))
		r.With(edit).Method("PUT", "/quotes/{id}", httpjson.Handler(h.updateQuote))
		r.With(edit).Method("POST", "/quotes/{id}/state", httpjson.Handler(h.setQuoteState))
		r.With(del).Method("POST", "/quotes/{id}/void", httpjson.Handler(h.voidQuote))
		r.With(create).Method("POST", "/quotes/{id}/order", httpjson.Handler(h.quoteToOrder))
		r.With(create).Method("POST", "/quotes/{id}/invoice", httpjson.Handler(h.quoteToInvoice))
		r.With(view).Method("GET", "/quotes/{id}/pdf", httpjson.Handler(h.quotePDF))

		r.With(view).Method("GET", "/orders", httpjson.Handler(h.listOrders))
		r.With(create).Method("POST", "/orders", httpjson.Handler(h.createOrder))
		r.With(view).Method("GET", "/orders/{id}", httpjson.Handler(h.getOrder))
		r.With(edit).Method("PUT", "/orders/{id}", httpjson.Handler(h.updateOrder))
		r.With(edit).Method("POST", "/orders/{id}/close", httpjson.Handler(h.closeOrder))
		r.With(del).Method("POST", "/orders/{id}/void", httpjson.Handler(h.voidOrder))
		r.With(create).Method("POST", "/orders/{id}/delivery", httpjson.Handler(h.orderToDelivery))
		r.With(create).Method("POST", "/orders/{id}/invoice", httpjson.Handler(h.orderToInvoice))
		r.With(view).Method("GET", "/orders/{id}/pdf", httpjson.Handler(h.orderPDF))

		r.With(view).Method("GET", "/deliveries", httpjson.Handler(h.listDeliveries))
		r.With(create).Method("POST", "/deliveries", httpjson.Handler(h.createDelivery))
		r.With(view).Method("GET", "/deliveries/{id}", httpjson.Handler(h.getDelivery))
		r.With(edit).Method("PUT", "/deliveries/{id}", httpjson.Handler(h.updateDelivery))
		r.With(del).Method("POST", "/deliveries/{id}/void", httpjson.Handler(h.voidDelivery))
		r.With(create).Method("POST", "/deliveries/{id}/invoice", httpjson.Handler(h.deliveryToInvoice))
		r.With(view).Method("GET", "/deliveries/{id}/pdf", httpjson.Handler(h.deliveryPDF))

		r.With(view).Method("GET", "/invoices", httpjson.Handler(h.listInvoices))
		r.With(create).Method("POST", "/invoices", httpjson.Handler(h.createInvoice))
		r.With(view).Method("GET", "/invoices/{id}", httpjson.Handler(h.getInvoice))
		r.With(edit).Method("PUT", "/invoices/{id}", httpjson.Handler(h.updateInvoice))
		r.With(del).Method("DELETE", "/invoices/{id}", httpjson.Handler(h.deleteDraft))
		r.With(edit).Method("POST", "/invoices/{id}/post", httpjson.Handler(h.postDraft))
		r.With(del).Method("POST", "/invoices/{id}/void", httpjson.Handler(h.voidInvoice))
		r.With(view).Method("GET", "/invoices/{id}/pdf", httpjson.Handler(h.invoicePDF))
		r.With(edit).Method("PUT", "/invoices/{id}/faktur", httpjson.Handler(h.setFaktur))
		r.With(edit).Method("POST", "/invoices/{id}/share", httpjson.Handler(h.shareInvoice))
		r.With(edit).Method("POST", "/invoices/{id}/send", httpjson.Handler(h.sendInvoice))
		r.With(edit).Method("POST", "/invoices/{id}/remind", httpjson.Handler(h.remindInvoice))

		r.With(view).Method("GET", "/payments", httpjson.Handler(h.listPayments))
		r.With(create).Method("POST", "/payments", httpjson.Handler(h.createPayment))
		r.With(view).Method("GET", "/payments/{id}", httpjson.Handler(h.getPayment))
		r.With(del).Method("POST", "/payments/{id}/void", httpjson.Handler(h.voidPayment))

		r.With(view).Method("GET", "/deposits", httpjson.Handler(h.listDeposits))
		r.With(create).Method("POST", "/deposits", httpjson.Handler(h.createDeposit))
		r.With(view).Method("GET", "/deposits/{id}", httpjson.Handler(h.getDeposit))
		r.With(del).Method("POST", "/deposits/{id}/void", httpjson.Handler(h.voidDeposit))
		r.With(create).Method("POST", "/deposits/{id}/apply", httpjson.Handler(h.applyDeposit))
		r.With(del).Method("POST", "/deposit-applications/{id}/void", httpjson.Handler(h.voidApplication))

		r.With(view).Method("GET", "/returns", httpjson.Handler(h.listReturns))
		r.With(create).Method("POST", "/returns", httpjson.Handler(h.createReturn))
		r.With(view).Method("GET", "/returns/{id}", httpjson.Handler(h.getReturn))
		r.With(del).Method("POST", "/returns/{id}/void", httpjson.Handler(h.voidReturn))
		r.With(view).Method("GET", "/returns/{id}/pdf", httpjson.Handler(h.returnPDF))

		r.With(view).Method("GET", "/payment-claims", httpjson.Handler(h.listClaims))
		r.With(view).Method("GET", "/payment-claims/{id}/proof", httpjson.Handler(h.claimProof))
		r.With(create).Method("POST", "/payment-claims/{id}/accept", httpjson.Handler(h.acceptClaim))
		r.With(edit).Method("POST", "/payment-claims/{id}/reject", httpjson.Handler(h.rejectClaim))

		r.Route("/reports", func(r chi.Router) {
			r.Use(view)
			r.Method("GET", "/ar-ageing", httpjson.Handler(h.ageingSummary))
			r.Method("GET", "/ar-ageing-detail", httpjson.Handler(h.ageingDetail))
			r.Method("GET", "/by-customer", httpjson.Handler(h.salesByCustomer))
			r.Method("GET", "/by-item", httpjson.Handler(h.salesByItem))
			r.Method("GET", "/invoices", httpjson.Handler(h.invoiceTaxList))
			r.Method("GET", "/payments", httpjson.Handler(h.paymentList))
		})
	})
	r.With(view).Method("GET", "/contacts/{id}/statement", httpjson.Handler(h.statement))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

// listParams are the common list filters.
type listParams struct {
	contactID *uuid.UUID
	from, to  *time.Time
	search    string
	status    string
	overdue   bool
	limit     int
	offset    int
}

func parseList(r *http.Request) (listParams, error) {
	qv := r.URL.Query()
	p := listParams{limit: 100, search: strings.TrimSpace(qv.Get("q")), status: qv.Get("status"), overdue: qv.Get("overdue") == "true"}
	if v := qv.Get("contact_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return p, httpjson.Invalid(map[string]string{"contact_id": "invalid"})
		}
		p.contactID = &id
	}
	for _, f := range []struct {
		key string
		dst **time.Time
	}{{"from", &p.from}, {"to", &p.to}} {
		if v := qv.Get(f.key); v != "" {
			t, err := time.Parse("2006-01-02", v)
			if err != nil {
				return p, httpjson.Invalid(map[string]string{f.key: "invalid_date"})
			}
			*f.dst = &t
		}
	}
	if v, err := strconv.Atoi(qv.Get("limit")); err == nil && v > 0 && v <= 500 {
		p.limit = v
	}
	if v, err := strconv.Atoi(qv.Get("offset")); err == nil && v >= 0 {
		p.offset = v
	}
	return p, nil
}

// where builds a filter on alias a (with date, contact_id, number columns).
func (p listParams) where(a string, args *[]any) string {
	var parts []string
	add := func(cond string, v any) {
		*args = append(*args, v)
		parts = append(parts, strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(*args))))
	}
	if p.contactID != nil {
		add(a+".contact_id = $?", *p.contactID)
	}
	if p.from != nil {
		add(a+".date >= $?", *p.from)
	}
	if p.to != nil {
		add(a+".date <= $?", *p.to)
	}
	if p.search != "" {
		add("("+a+".number ILIKE $? OR c.name ILIKE $? OR "+a+".reference ILIKE $?)", "%"+p.search+"%")
	}
	if len(parts) == 0 {
		return ""
	}
	return " AND " + strings.Join(parts, " AND ")
}

// today is the current WIB date.
func today() time.Time { return plans.Today(time.Now()) }

// checkAccount verifies a cash/bank (or any postable) account of the business.
func checkAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, field string, cashOnly bool) error {
	var cat string
	var header, archived bool
	err := q.QueryRow(ctx, `SELECT category, is_header, is_archived FROM accounts WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id).
		Scan(&cat, &header, &archived)
	if err != nil || header || archived || (cashOnly && cat != "cash_bank") {
		return httpjson.Invalid(map[string]string{field: "invalid_account"})
	}
	return nil
}

func nz(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}
