package sales

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// InvoiceEmail is an email about an invoice: the invoice itself, a reminder,
// or the receipt of a payment on it. Status is queued, sent or failed.
type InvoiceEmail struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"` // invoice, reminder, receipt
	To        []string   `json:"to"`
	Status    string     `json:"status"`
	Error     string     `json:"error"`
	CreatedAt time.Time  `json:"created_at"`
	SentAt    *time.Time `json:"sent_at"`
	// Automatic: sent by a schedule, not by a person or agent.
	Automatic bool `json:"automatic"`
}

// InvoiceEmails lists the latest emails about an invoice, oldest first.
func InvoiceEmails(ctx context.Context, q dbx.Querier, invoiceID uuid.UUID) ([]InvoiceEmail, error) {
	rows, err := q.Query(ctx, `
		SELECT * FROM (
			SELECT e.id, e.kind, e.to_addresses, e.status, e.error, e.created_at, e.sent_at, e.kind = 'reminder' AND e.created_by IS NULL
			  FROM email_log e
			 WHERE e.business_id = $1 AND (
			       (e.entity = 'sales_invoice' AND e.entity_id = $2)
			    OR (e.entity = 'sales_payment' AND e.entity_id IN (
			         SELECT payment_id FROM sales_payment_lines WHERE business_id = $1 AND invoice_id = $2)))
			 ORDER BY e.created_at DESC LIMIT 50
		) x ORDER BY created_at`, tenancy.From(ctx).ID, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InvoiceEmail{}
	for rows.Next() {
		var x InvoiceEmail
		if err := rows.Scan(&x.ID, &x.Kind, &x.To, &x.Status, &x.Error, &x.CreatedAt, &x.SentAt, &x.Automatic); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
