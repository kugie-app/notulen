package purchases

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

// Opening bills: a supplier's payable entered with the opening balances
// becomes a posted bill (Dr opening balance equity, Cr payable, no tax), so
// AP ageing shows it and bill payments settle it. The supplier's own
// number is kept as the supplier invoice number.
func init() {
	ledger.RegisterOpeningSubledger(ledger.OpeningSubledger{
		Category: "payable",
		Take: func(ctx context.Context, q dbx.Querier, accountID, contactID uuid.UUID) (bool, error) {
			var override *uuid.UUID
			err := q.QueryRow(ctx, `SELECT ap_account_id FROM contacts WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, contactID).Scan(&override)
			if err != nil {
				return false, err
			}
			if override != nil {
				return *override == accountID, nil
			}
			ap, err := ledger.Mapped(ctx, q, "ap")
			return ap == accountID, err
		},
		Replace: replaceOpeningBills,
		List:    listOpeningBills,
	})
}

func replaceOpeningBills(ctx context.Context, q dbx.Querier, docs []ledger.OpeningDoc) error {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `SELECT id, number, supplier_invoice_number, paid + credited > 0, supplier_id, total, date, due_date FROM purchase_bills
		WHERE business_id = $1 AND is_opening AND status <> 'void' FOR UPDATE`, b.ID)
	if err != nil {
		return err
	}
	type old struct {
		id           uuid.UUID
		number, supp string
		paid         bool
		contact      uuid.UUID
		total        money.D
		date, due    time.Time
	}
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.id, &o.number, &o.supp, &o.paid, &o.contact, &o.total, &o.date, &o.due); err != nil {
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
		num := d.Number
		if num == "" {
			num = "Saldo awal"
		}
		d.Number = num
		return d.Same(o.contact, o.supp, o.total, o.date, o.due)
	})
	for i, o := range olds {
		if kept[i] {
			continue
		}
		if o.paid {
			return httpjson.Conflict("opening_document_paid", "opening bill "+o.supp+" ("+o.number+") already has payments; void them first, or leave payable lines with contact_id out to keep the opening bills")
		}
		if err := VoidBill(ctx, q, o.id); err != nil {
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
		ref := d.Number
		if ref == "" {
			ref = "Saldo awal"
		}
		bill := &Bill{SupplierID: d.ContactID, Date: datex.Of(d.Date), SupplierInvoiceNumber: ref, PricesIncludeTax: &no, Memo: "Saldo awal utang",
			Lines: []BillLine{{LineType: LineAccount, AccountID: &obe, Description: "Saldo awal utang " + ref, Qty: decimal.NewFromInt(1), UnitPrice: d.Amount, TaxIDs: []uuid.UUID{}}}}
		if !d.DueDate.IsZero() {
			bill.DueDate = datex.Of(d.DueDate)
		}
		if err := SaveBill(ctx, q, bill); err != nil {
			return lineError(d.Line, err)
		}
		if _, err := q.Exec(ctx, `UPDATE purchase_bills SET is_opening = true WHERE id = $1`, bill.ID); err != nil {
			return err
		}
	}
	return nil
}

func listOpeningBills(ctx context.Context, q dbx.Querier) ([]ledger.OpeningDocInfo, error) {
	b := tenancy.From(ctx)
	ap, err := ledger.Mapped(ctx, q, "ap")
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT p.id, p.supplier_invoice_number, p.date::text, p.due_date::text, COALESCE(c.ap_account_id, $2), p.supplier_id, c.name, p.total, p.balance
		FROM purchase_bills p JOIN contacts c ON c.id = p.supplier_id
		WHERE p.business_id = $1 AND p.is_opening AND p.status <> 'void' ORDER BY c.name, p.date, p.number`, b.ID, ap)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ledger.OpeningDocInfo{}
	for rows.Next() {
		d := ledger.OpeningDocInfo{Kind: "bill"}
		if err := rows.Scan(&d.ID, &d.Number, &d.Date, &d.DueDate, &d.AccountID, &d.ContactID, &d.Contact, &d.Amount, &d.Balance); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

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
