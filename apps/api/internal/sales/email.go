package sales

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/emailx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func publicURL(cfg *config.Config, token string) string {
	if token == "" {
		return ""
	}
	return strings.TrimRight(cfg.AppBaseURL, "/") + "/i/" + token
}

// mailData is the template data for invoice, reminder and receipt emails.
type mailData struct {
	Business, Customer, Number, Amount, Balance, DueDate, URL, Message, PaymentNumber, PaidDate string
}

func invoiceMailData(b tenancy.Business, cfg *config.Config, inv *Invoice, message string) mailData {
	lang := b.Locale
	return mailData{Business: b.Name, Customer: inv.ContactName, Number: inv.Number, Amount: rp(inv.Total, lang), Balance: rp(inv.Balance, lang),
		DueDate: fmtDate(inv.DueDate.Time, lang), URL: publicURL(cfg, inv.shareToken), Message: message}
}

func contactEmails(ctx context.Context, q dbx.Querier, contactID uuid.UUID, fallback string) []string {
	var emails []string
	_ = q.QueryRow(ctx, `SELECT emails FROM contacts WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, contactID).Scan(&emails)
	if len(emails) == 0 && fallback != "" {
		emails = []string{fallback}
	}
	return emails
}

// SendInvoiceRequest is POST /sales/invoices/{id}/send and /remind.
type SendInvoiceRequest struct {
	To        []string `json:"to"`
	CC        []string `json:"cc"`
	Subject   string   `json:"subject"`
	Message   string   `json:"message"`
	AttachPDF bool     `json:"attach_pdf"`
}

func cleanAddrs(list []string, field string) ([]string, error) {
	out := []string{}
	for _, a := range list {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if !strings.Contains(a, "@") || strings.ContainsAny(a, " <>\r\n,;") {
			return nil, httpjson.Invalid(map[string]string{field: "invalid_email"})
		}
		out = append(out, a)
	}
	return out, nil
}

// sendInvoiceMail renders key for inv and sends it under the cap. It must
// run inside tx; attachments must already be stored.
func sendInvoiceMail(ctx context.Context, d *app.Deps, tx pgx.Tx, inv *Invoice, key, kind string, req SendInvoiceRequest, attachments ...jobs.AttachmentRef) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	r, err := email.Render(key, b.Locale, invoiceMailData(b, d.Cfg, inv, req.Message), footer(d, b))
	if err != nil {
		return uuid.Nil, err
	}
	subject := r.Subject
	if s := strings.TrimSpace(req.Subject); s != "" {
		subject = s
	}
	id := inv.ID
	return emailx.SendCustomerEmail(ctx, tx, d, b, emailx.CustomerEmail{Kind: kind, Entity: "sales_invoice", EntityID: &id,
		Message: email.Message{To: req.To, CC: req.CC, Subject: subject, HTML: r.HTML, Text: r.Text}}, attachments...)
}

// footer is the plan footer for customer emails (white label hides it).
func footer(d *app.Deps, b tenancy.Business) string {
	if plans.For(d.Cfg, b).WhiteLabel {
		return ""
	}
	return app.Footer(b)
}

func (h *handlers) mailInvoice(w http.ResponseWriter, r *http.Request, key, kind string) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req SendInvoiceRequest
	if r.ContentLength != 0 {
		if err := httpjson.Decode(r, &req); err != nil {
			return err
		}
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	if err := ensureToken(ctx, h.d.Pool, id); err != nil {
		return err
	}
	inv, err := GetInvoice(ctx, h.d.Pool, id)
	if err != nil {
		return err
	}
	if inv.State != "posted" {
		return httpjson.Conflict("not_posted", "only a posted invoice can be sent")
	}
	if kind == "reminder" && inv.Status == "paid" {
		return httpjson.Conflict("invoice_paid", "this invoice is already paid")
	}
	if len(req.To) == 0 {
		req.To = contactEmails(ctx, h.d.Pool, inv.ContactID, inv.BuyerEmail)
	}
	if req.To, err = cleanAddrs(req.To, "to"); err != nil {
		return err
	}
	if req.CC, err = cleanAddrs(req.CC, "cc"); err != nil {
		return err
	}
	if len(req.To) == 0 {
		return httpjson.Invalid(map[string]string{"to": "required"})
	}
	var atts []jobs.AttachmentRef
	if req.AttachPDF {
		if h.d.Files == nil {
			return httpjson.NewError(http.StatusServiceUnavailable, "storage_unavailable", "file storage is not configured, so the PDF cannot be attached")
		}
		data, err := h.invoicePDFBytes(ctx, inv)
		if err != nil {
			return err
		}
		name := export.SafeFileName(inv.Number) + ".pdf"
		objKey := fmt.Sprintf("b/%s/sales/invoices/%s/%s", b.ID, inv.ID, name)
		if _, err := h.d.Files.Put(ctx, objKey, bytes.NewReader(data), int64(len(data)), "application/pdf"); err != nil {
			return err
		}
		atts = append(atts, jobs.AttachmentRef{Key: objKey, FileName: name, ContentType: "application/pdf"})
	}
	var logID uuid.UUID
	col := "last_sent_at"
	if kind == "reminder" {
		col = "last_reminded_at"
	}
	err = h.tx(r, func(tx pgx.Tx) error {
		if logID, err = sendInvoiceMail(ctx, h.d, tx, inv, key, kind, req, atts...); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE sales_invoices SET `+col+` = now() WHERE id = $1`, inv.ID)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"email_log_id": logID, "to": req.To, "public_url": publicURL(h.d.Cfg, inv.shareToken)})
	return nil
}

func (h *handlers) sendInvoice(w http.ResponseWriter, r *http.Request) error {
	return h.mailInvoice(w, r, "invoice", "invoice")
}

func (h *handlers) remindInvoice(w http.ResponseWriter, r *http.Request) error {
	return h.mailInvoice(w, r, "payment_reminder", "reminder")
}

// SendReceipt emails a payment receipt to the customer inside tx. It is
// best effort: no customer email, or the daily cap reached, skips it (the
// payment still saves).
func SendReceipt(ctx context.Context, d *app.Deps, tx pgx.Tx, paymentID uuid.UUID) error {
	p, err := GetPayment(ctx, tx, paymentID)
	if err != nil {
		return err
	}
	to := contactEmails(ctx, tx, p.ContactID, "")
	if len(to) == 0 {
		return nil
	}
	b := tenancy.From(ctx)
	numbers := make([]string, 0, len(p.Lines))
	for _, l := range p.Lines {
		numbers = append(numbers, l.InvoiceNumber)
	}
	data := mailData{Business: b.Name, Customer: p.ContactName, Number: strings.Join(numbers, ", "), Amount: rp(*p.Amount, b.Locale),
		PaymentNumber: p.Number, PaidDate: fmtDate(p.Date.Time, b.Locale)}
	if data.Number == "" {
		data.Number = p.Number
	}
	r, err := email.Render("payment_receipt", b.Locale, data, footer(d, b))
	if err != nil {
		return err
	}
	sp, err := tx.Begin(ctx) // savepoint: a refused email must not undo the payment
	if err != nil {
		return err
	}
	id := p.ID
	_, err = emailx.SendCustomerEmail(ctx, sp, d, b, emailx.CustomerEmail{Kind: "receipt", Entity: "sales_payment", EntityID: &id,
		Message: email.Message{To: to, Subject: r.Subject, HTML: r.HTML, Text: r.Text}})
	if err != nil {
		_ = sp.Rollback(ctx)
		var he *httpjson.Error
		if errors.As(err, &he) {
			if d.Log != nil {
				d.Log.Info("payment receipt not sent", "business", b.ID, "payment", p.Number, "reason", he.Code)
			}
			return nil
		}
		return err
	}
	return sp.Commit(ctx)
}

func (h *handlers) sendReceipt(ctx context.Context, tx pgx.Tx, paymentID uuid.UUID, _ bool) error {
	return SendReceipt(ctx, h.d, tx, paymentID)
}

// ---- automatic reminders ----

// ReminderArgs is the daily job that emails overdue reminders.
type ReminderArgs struct{}

func (ReminderArgs) Kind() string { return "sales_invoice_reminders" }

// ReminderWorker runs ReminderArgs.
type ReminderWorker struct {
	river.WorkerDefaults[ReminderArgs]
	d *app.Deps
}

func (w *ReminderWorker) Work(ctx context.Context, _ *river.Job[ReminderArgs]) error {
	_, err := RunReminders(ctx, w.d, time.Now())
	return err
}

// RunReminders sends the automatic reminders due today for every business
// whose invoice_settings.reminders is set: for each configured day offset
// (relative to the due date) each unpaid posted invoice gets one reminder.
// A business that reaches its daily email cap is skipped with a log line.
// It returns how many reminders were queued.
func RunReminders(ctx context.Context, d *app.Deps, now time.Time) (int, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id FROM businesses WHERE invoice_settings ? 'reminders'`)
	if err != nil {
		return 0, err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	day := plans.Today(now)
	sent := 0
	for _, bizID := range ids {
		n, err := remindBusiness(ctx, d, bizID, day)
		sent += n
		if err != nil {
			if d.Log != nil {
				d.Log.Error("sales reminders failed", "business", bizID, "err", err)
			}
		}
	}
	return sent, nil
}

func remindBusiness(ctx context.Context, d *app.Deps, bizID uuid.UUID, day time.Time) (int, error) {
	bctx, _, biz, err := businessContext(ctx, d.Pool, bizID, "Pengingat otomatis")
	if err != nil {
		return 0, err
	}
	settings := ParseInvoiceSettings(biz.InvoiceSettings)
	sent := 0
	for _, offset := range settings.Reminders {
		rows, err := d.Pool.Query(bctx, `
			SELECT h.id FROM sales_invoices h
			WHERE h.business_id = $1 AND h.state = 'posted' AND h.paid_amount < h.total AND h.due_date + $2::int = $3::date
			  AND NOT EXISTS (SELECT 1 FROM sales_invoice_reminders r WHERE r.invoice_id = h.id AND r.days_offset = $2)
			ORDER BY h.due_date, h.number`, bizID, offset, day)
		if err != nil {
			return sent, err
		}
		var invs []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return sent, err
			}
			invs = append(invs, id)
		}
		rows.Close()
		for _, id := range invs {
			if err := ensureToken(bctx, d.Pool, id); err != nil {
				return sent, err
			}
			inv, err := GetInvoice(bctx, d.Pool, id)
			if err != nil {
				return sent, err
			}
			to := contactEmails(bctx, d.Pool, inv.ContactID, inv.BuyerEmail)
			if len(to) == 0 {
				continue
			}
			err = dbx.WithTx(bctx, d.Pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(bctx, `INSERT INTO sales_invoice_reminders (invoice_id, days_offset) VALUES ($1, $2)`, id, offset); err != nil {
					return err
				}
				if _, err := sendInvoiceMail(bctx, d, tx, inv, "payment_reminder", "reminder", SendInvoiceRequest{To: to}); err != nil {
					return err
				}
				_, err := tx.Exec(bctx, `UPDATE sales_invoices SET last_reminded_at = now() WHERE id = $1`, id)
				return err
			})
			var he *httpjson.Error
			if errors.As(err, &he) && he.Code == "email_limit_reached" {
				if d.Log != nil {
					d.Log.Info("sales reminders skipped: daily email cap reached", "business", bizID)
				}
				return sent, nil
			}
			if err != nil {
				return sent, err
			}
			sent++
		}
	}
	return sent, nil
}
