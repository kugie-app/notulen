package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Opening invoices: a customer's receivable entered with the opening
// balances becomes a posted invoice (Dr receivable, Cr opening balance
// equity, no tax), so ageing, reminders and payments work on it.
func init() {
	ledger.RegisterOpeningSubledger(ledger.OpeningSubledger{
		Category: "receivable",
		Take: func(ctx context.Context, q dbx.Querier, accountID, contactID uuid.UUID) (bool, error) {
			var override *uuid.UUID
			err := q.QueryRow(ctx, `SELECT ar_account_id FROM contacts WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, contactID).Scan(&override)
			if err != nil {
				return false, err
			}
			ar, err := arAccount(ctx, q, override)
			return ar == accountID, err
		},
		Replace: replaceOpeningInvoices,
		List:    listOpeningInvoices,
	})
}

func replaceOpeningInvoices(ctx context.Context, q dbx.Querier, docs []ledger.OpeningDoc) error {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `SELECT id, number, paid_amount > 0, contact_id, total, date, due_date FROM sales_invoices
		WHERE business_id = $1 AND is_opening AND state <> 'void' FOR UPDATE`, b.ID)
	if err != nil {
		return err
	}
	type old struct {
		id        uuid.UUID
		number    string
		paid      bool
		contact   uuid.UUID
		total     money.D
		date, due time.Time
	}
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.id, &o.number, &o.paid, &o.contact, &o.total, &o.date, &o.due); err != nil {
			rows.Close()
			return err
		}
		olds = append(olds, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	docs, kept := ledger.KeepSame(docs, len(olds), func(d ledger.OpeningDoc, i int) bool {
		o := olds[i]
		return d.Same(o.contact, o.number, o.total, o.date, o.due)
	})
	for i, o := range olds {
		if kept[i] {
			continue
		}
		if o.paid {
			return httpjson.Conflict("opening_document_paid", "opening invoice "+o.number+" already has payments; void them first, or leave receivable lines with contact_id out to keep the opening invoices")
		}
		if err := VoidInvoice(ctx, q, o.id); err != nil {
			return err
		}
		// Free the number for the invoice that replaces it.
		if _, err := q.Exec(ctx, `UPDATE sales_invoices SET number = number || '~' || left(id::text, 8) WHERE id = $1`, o.id); err != nil {
			return err
		}
	}
	if len(docs) == 0 {
		return nil
	}
	obe, err := ledger.Mapped(ctx, q, "opening_balance_equity")
	if err != nil {
		return err
	}
	no := false
	for _, d := range docs {
		desc := "Saldo awal piutang"
		if d.Number != "" {
			desc += " " + d.Number
		}
		inv := &Invoice{Doc: Doc{ContactID: d.ContactID, Date: datex.Of(d.Date), Number: d.Number, PricesIncludeTax: &no, Notes: "Saldo awal piutang",
			Lines: []Line{{Description: desc, Qty: decimal.NewFromInt(1), UnitPrice: d.Amount, AccountID: &obe, TaxIDs: []uuid.UUID{}}}}}
		if !d.DueDate.IsZero() {
			inv.DueDate = datex.Of(d.DueDate)
		}
		if err := SaveInvoice(ctx, q, inv); err != nil {
			return lineError(d.Line, err)
		}
		if _, err := q.Exec(ctx, `UPDATE sales_invoices SET is_opening = true WHERE id = $1`, inv.ID); err != nil {
			return err
		}
		if err := ensureToken(ctx, q, inv.ID); err != nil {
			return err
		}
	}
	return nil
}

func listOpeningInvoices(ctx context.Context, q dbx.Querier) ([]ledger.OpeningDocInfo, error) {
	b := tenancy.From(ctx)
	ar, err := ledger.Mapped(ctx, q, "ar")
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT i.id, i.number, i.date::text, i.due_date::text, COALESCE(c.ar_account_id, $2), i.contact_id, c.name, i.total, i.total - i.paid_amount
		FROM sales_invoices i JOIN contacts c ON c.id = i.contact_id
		WHERE i.business_id = $1 AND i.is_opening AND i.state <> 'void' ORDER BY c.name, i.date, i.number`, b.ID, ar)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ledger.OpeningDocInfo{}
	for rows.Next() {
		d := ledger.OpeningDocInfo{Kind: "invoice"}
		if err := rows.Scan(&d.ID, &d.Number, &d.Date, &d.DueDate, &d.AccountID, &d.ContactID, &d.Contact, &d.Amount, &d.Balance); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// lineError moves a document's field errors under the opening line they
// came from: number becomes lines.3.number.
func lineError(line int, err error) error {
	var he *httpjson.Error
	if !errors.As(err, &he) || len(he.Fields) == 0 {
		return err
	}
	f := map[string]string{}
	for k, v := range he.Fields {
		f[fmt.Sprintf("lines.%d.%s", line, k)] = v
	}
	return httpjson.Invalid(f)
}
