package banking

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/expenses"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Open document types a statement line can pay.
const (
	DocInvoice = "sales_invoice"
	DocBill    = "purchase_bill"
	DocExpense = "expense"
)

// maxPaymentSuggestions keeps a common amount from filling the list.
const maxPaymentSuggestions = 4

// OpenDocument is an unpaid invoice, bill or pay-later expense that a
// statement line may be the payment of.
type OpenDocument struct {
	Type        string     `json:"type"` // sales_invoice, purchase_bill, expense
	ID          uuid.UUID  `json:"id"`
	Number      string     `json:"number"`
	Reference   string     `json:"reference"` // the supplier's invoice number
	ContactID   *uuid.UUID `json:"contact_id"`
	ContactName string     `json:"contact_name"`
	Date        time.Time  `json:"date"`
	DueDate     *time.Time `json:"due_date"`
	Balance     money.D    `json:"balance"`
	// Withheld is the PPh the customer keeps back when they pay the whole
	// invoice (sales invoices only): the bank then shows Balance - Withheld.
	Withheld money.D `json:"withheld"`

	withholdings []sales.Withholding
}

// openDocuments returns what is still to be paid: sales invoices when in,
// bills and pay-later expenses otherwise. Only documents the user may record
// a payment for. id limits it to one document.
func openDocuments(ctx context.Context, q dbx.Querier, in bool, id *uuid.UUID) ([]OpenDocument, error) {
	b := tenancy.From(ctx)
	out := []OpenDocument{}
	load := func(sql string) error {
		rows, err := q.Query(ctx, sql, b.ID, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d OpenDocument
			var taxes []byte
			var untouched bool
			if err := rows.Scan(&d.Type, &d.ID, &d.Number, &d.Reference, &d.ContactID, &d.ContactName, &d.Date, &d.DueDate, &d.Balance, &taxes, &untouched); err != nil {
				return err
			}
			// Part of the invoice was settled already, so what is left of its PPh is unknown.
			if untouched {
				if err := d.expectWithholding(taxes); err != nil {
					return err
				}
			}
			out = append(out, d)
		}
		return rows.Err()
	}
	if in {
		if !b.Can(tenancy.ModSales, tenancy.Create) {
			return out, nil
		}
		return out, load(`
			SELECT 'sales_invoice', i.id, i.number, '', i.contact_id, c.name, i.date, i.due_date, i.total - i.paid_amount, i.taxes, i.paid_amount = 0
			FROM sales_invoices i JOIN contacts c ON c.id = i.contact_id
			WHERE i.business_id = $1 AND ($2::uuid IS NULL OR i.id = $2) AND i.state = 'posted' AND i.total > i.paid_amount
			ORDER BY i.due_date, i.number`)
	}
	if b.Can(tenancy.ModPurchases, tenancy.Create) {
		if err := load(`
			SELECT 'purchase_bill', p.id, p.number, p.supplier_invoice_number, p.supplier_id, c.name, p.date, p.due_date, p.balance, '[]'::jsonb, false
			FROM purchase_bills p JOIN contacts c ON c.id = p.supplier_id
			WHERE p.business_id = $1 AND ($2::uuid IS NULL OR p.id = $2) AND p.status IN ('open','partial') AND p.balance > 0
			ORDER BY p.due_date, p.number`); err != nil {
			return nil, err
		}
	}
	if b.Can(tenancy.ModExpenses, tenancy.Create) {
		if err := load(`
			SELECT 'expense', e.id, e.number, '', e.contact_id, COALESCE(c.name, ''), e.date, e.due_date, e.amount_due - e.amount_paid, '[]'::jsonb, false
			FROM expenses e LEFT JOIN contacts c ON c.id = e.contact_id
			WHERE e.business_id = $1 AND ($2::uuid IS NULL OR e.id = $2) AND e.pay_later AND e.status IN ('unpaid','partial') AND e.amount_due > e.amount_paid
			ORDER BY e.due_date, e.number`); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// expectWithholding reads the PPh on the invoice from its saved taxes.
func (d *OpenDocument) expectWithholding(taxes []byte) error {
	var ts []tax.TaxAmount
	if err := json.Unmarshal(taxes, &ts); err != nil {
		return err
	}
	for i := range ts {
		x := ts[i]
		if !x.IsWithholding || !x.Amount.IsPositive() {
			continue
		}
		d.Withheld = d.Withheld.Add(x.Amount)
		d.withholdings = append(d.withholdings, sales.Withholding{TaxID: &x.TaxID, Kind: x.Kind, Rate: x.Rate, Base: x.Base, Amount: x.Amount})
	}
	return nil
}

// net reports whether amt is the whole invoice after the customer's PPh.
func (d OpenDocument) net(amt money.D) bool {
	return d.Withheld.IsPositive() && amt.Equal(d.Balance.Sub(d.Withheld))
}

func alnum(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, s)
}

var legalForms = map[string]bool{"PT": true, "CV": true, "UD": true, "PD": true, "FA": true, "TBK": true, "PERSERO": true, "LTD": true, "INC": true, "PTE": true}

// namesContact reports whether a statement description names the contact.
// Banks cut names short, so the first two words of a longer name are enough.
func namesContact(desc, name string) bool {
	words := []string{}
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if w = strings.ToUpper(w); !legalForms[w] {
			words = append(words, w)
		}
	}
	d := alnum(desc)
	if full := strings.Join(words, ""); len(full) >= 5 && strings.Contains(d, full) {
		return true
	}
	if len(words) > 2 {
		if two := words[0] + words[1]; len(two) >= 8 && strings.Contains(d, two) {
			return true
		}
	}
	return false
}

func namesDocument(desc string, o OpenDocument) bool {
	d := alnum(desc)
	for _, n := range []string{o.Number, o.Reference} {
		if n = alnum(n); len(n) >= 5 && strings.Contains(d, n) {
			return true
		}
	}
	return false
}

// suggestPayments scores open documents as what a statement line pays. All
// score below a booked line close in date: when the payment is in the books
// already it must be matched, not recorded twice.
func suggestPayments(l sqlc.BankStatementLine, docs []OpenDocument) []Suggestion {
	amt := l.Amount.Abs()
	out := []Suggestion{}
	for i := range docs {
		d := &docs[i]
		if d.Date.After(l.Date) || (d.Type == DocInvoice) != l.Amount.IsPositive() {
			continue
		}
		s := Suggestion{Kind: "payment", Document: d}
		full := amt.Equal(d.Balance) || d.net(amt)
		switch {
		case full && namesDocument(l.Description, *d):
			s.Score, s.Reason = 48, "reference"
		case full && namesContact(l.Description, d.ContactName):
			s.Score, s.Reason = 44, "contact"
		case amt.LessThan(d.Balance) && namesDocument(l.Description, *d):
			s.Score, s.Reason, s.Partial = 40, "reference", true
		case full:
			// Only the amount fits: weaker than a rule the user wrote.
			s.Score, s.Reason = 25, "amount"
		default:
			continue
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > maxPaymentSuggestions {
		out = out[:maxPaymentSuggestions]
	}
	return out
}

// payDocument records the statement line as a payment of an open document,
// through the module that owns it. It returns the payment's journal source.
func payDocument(ctx context.Context, q dbx.Querier, l sqlc.BankStatementLine, in CreateInput) (string, uuid.UUID, error) {
	fail := func(err error) (string, uuid.UUID, error) { return "", uuid.Nil, err }
	mod := map[string]tenancy.Module{DocInvoice: tenancy.ModSales, DocBill: tenancy.ModPurchases, DocExpense: tenancy.ModExpenses}[in.DocumentType]
	if mod == "" {
		return fail(httpjson.Invalid(map[string]string{"document_type": "invalid"}))
	}
	if in.DocumentID == nil {
		return fail(httpjson.Invalid(map[string]string{"document_id": "required"}))
	}
	if err := tenancy.Check(ctx, mod, tenancy.Create); err != nil {
		return fail(err)
	}
	if (in.DocumentType == DocInvoice) != l.Amount.IsPositive() {
		return fail(httpjson.Invalid(map[string]string{"document_type": "invalid"}))
	}
	docs, err := openDocuments(ctx, q, l.Amount.IsPositive(), in.DocumentID)
	if err != nil {
		return fail(err)
	}
	if len(docs) != 1 || docs[0].Type != in.DocumentType {
		return fail(httpjson.Conflict("document_not_open", "this document is not open any more"))
	}
	d := docs[0]
	amt := l.Amount.Abs()
	if amt.GreaterThan(d.Balance) {
		return fail(httpjson.Conflict("exceeds_open_amount", "the statement line is more than what is still open on this document"))
	}
	memo := strings.TrimSpace(in.Description)
	if memo == "" {
		memo = l.Description
	}
	switch d.Type {
	case DocInvoice:
		pl := sales.PaymentLine{InvoiceID: d.ID, Amount: amt}
		if d.net(amt) {
			pl.Amount, pl.Withholdings = d.Balance, d.withholdings
		}
		p := sales.Payment{Date: datex.Of(l.Date), ContactID: *d.ContactID, AccountID: &l.AccountID, Amount: &amt, Reference: l.Reference, Notes: memo, Lines: []sales.PaymentLine{pl}}
		if err := sales.SavePayment(ctx, q, &p); err != nil {
			return fail(err)
		}
		return sales.SourcePayment, p.ID, nil
	case DocBill:
		p := purchases.Payment{Date: datex.Of(l.Date), SupplierID: *d.ContactID, AccountID: l.AccountID, Amount: amt, Reference: l.Reference, Memo: memo,
			Allocations: []purchases.Allocation{{BillID: d.ID, Amount: amt}}}
		if err := purchases.SavePayment(ctx, q, &p); err != nil {
			return fail(err)
		}
		return purchases.SourcePayment, p.ID, nil
	default:
		p, err := expenses.Pay(ctx, q, d.ID, expenses.PaymentInput{Date: datex.Of(l.Date), AccountID: l.AccountID, Amount: amt, Memo: memo})
		if err != nil {
			return fail(err)
		}
		return expenses.SourcePayment, p.ID, nil
	}
}
