package vat

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/coretax"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Withholding is PPh the business withheld (on a purchase bill or an
// expense) or that a customer withheld from it (prepaid PPh, on a sales
// payment).
type Withholding struct {
	ID             uuid.UUID `json:"id"`
	SourceType     string    `json:"source_type"` // purchase_bill, purchase_payment, expense, sales_payment
	SourceID       uuid.UUID `json:"source_id"`
	DocumentNumber string    `json:"document_number"`
	// Reference is the counterpart's document number when known (supplier
	// invoice number, or the invoice a customer paid).
	Reference    string     `json:"reference"`
	Date         datex.Date `json:"date"`
	ContactID    *uuid.UUID `json:"contact_id"`
	ContactName  string     `json:"contact_name"`
	ContactTIN   string     `json:"contact_tin"`
	ContactIDTKU string     `json:"contact_idtku"`
	Kind         string     `json:"kind"`
	ObjectCode   string     `json:"object_code"`
	ObjectName   string     `json:"object_name"`
	Rate         money.D    `json:"rate"`
	Base         money.D    `json:"base"`
	Amount       money.D    `json:"amount"`
	SlipNumber   string     `json:"slip_number"`
	SlipDate     *time.Time `json:"slip_date"`
	Path         string     `json:"path"`
	// DocumentDate is the date of the document the slip refers to: the bill's
	// even when a later payment withheld the PPh.
	DocumentDate datex.Date `json:"document_date"`
}

// WithholdingFilter filters the withholding lists.
type WithholdingFilter struct {
	From, To time.Time
	Kind     string // PPH23, PPH4_2, ... ("" = all)
	// MissingSlip limits to withholdings without a slip number.
	MissingSlip bool
}

func (f WithholdingFilter) clause(args *[]any, alias string) string {
	s := ""
	if f.Kind != "" {
		*args = append(*args, f.Kind)
		s += fmt.Sprintf(" AND %s.kind = $%d", alias, len(*args))
	}
	if f.MissingSlip {
		s += " AND " + alias + ".slip_number = ''"
	}
	return s
}

// Withheld lists PPh withheld by the business (purchase bills and expenses
// that are not void) dated From..To, by date.
func Withheld(ctx context.Context, q dbx.Querier, f WithholdingFilter) ([]Withholding, error) {
	args := []any{tenancy.From(ctx).ID, f.From, f.To}
	wp := f.clause(&args, "w")
	rows, err := q.Query(ctx, `
		SELECT w.id, CASE WHEN w.payment_id IS NULL THEN 'purchase_bill' ELSE 'purchase_payment' END, COALESCE(w.payment_id, b.id), b.number, b.supplier_invoice_number, w.date, c.id, c.name, c.tax_id_number, c.nitku,
		       w.kind, w.object_code, w.object_name, w.rate, w.base, w.amount, w.slip_number, w.slip_date, b.date
		FROM purchase_withholdings w JOIN purchase_bills b ON b.id = w.bill_id JOIN contacts c ON c.id = w.supplier_id
		WHERE w.business_id = $1 AND b.status <> 'void' AND w.date BETWEEN $2 AND $3`+wp+`
		UNION ALL
		SELECT w.id, 'expense', e.id, e.number, '', e.date, c.id, COALESCE(c.name, ''), COALESCE(c.tax_id_number, ''), COALESCE(c.nitku, ''),
		       w.kind, w.object_code, w.object_name, w.rate, w.base, w.amount, w.slip_number, w.slip_date, e.date
		FROM expense_withholdings w JOIN expenses e ON e.id = w.expense_id LEFT JOIN contacts c ON c.id = e.contact_id
		WHERE w.business_id = $1 AND e.status <> 'void' AND e.date BETWEEN $2 AND $3`+wp+`
		ORDER BY 6, 4, 11`, args...)
	if err != nil {
		return nil, err
	}
	return scanWithholdings(rows)
}

// Prepaid lists PPh customers withheld from the business (dipotong pihak
// lain), from posted sales payments dated From..To: PPh credits.
func Prepaid(ctx context.Context, q dbx.Querier, f WithholdingFilter) ([]Withholding, error) {
	args := []any{tenancy.From(ctx).ID, f.From, f.To}
	w := f.clause(&args, "w")
	rows, err := q.Query(ctx, `
		SELECT w.id, 'sales_payment', p.id, p.number, h.number, p.date, c.id, c.name, c.tax_id_number, c.nitku,
		       w.kind, '', '', w.rate, w.base, w.amount, w.slip_number, w.slip_date, h.date
		FROM sales_withholdings w JOIN sales_payments p ON p.id = w.payment_id JOIN sales_invoices h ON h.id = w.invoice_id
		JOIN contacts c ON c.id = p.contact_id
		WHERE w.business_id = $1 AND p.state = 'posted' AND p.date BETWEEN $2 AND $3`+w+`
		ORDER BY p.date, p.number`, args...)
	if err != nil {
		return nil, err
	}
	return scanWithholdings(rows)
}

type pgRows interface {
	Next() bool
	Scan(...any) error
	Close()
	Err() error
}

var withholdingPaths = map[string]string{"purchase_bill": "/purchases/bills/", "purchase_payment": "/purchases/payments/", "expense": "/expenses/", "sales_payment": "/sales/payments/"}

func scanWithholdings(rows pgRows) ([]Withholding, error) {
	defer rows.Close()
	out := []Withholding{}
	for rows.Next() {
		var w Withholding
		if err := rows.Scan(&w.ID, &w.SourceType, &w.SourceID, &w.DocumentNumber, &w.Reference, &w.Date.Time, &w.ContactID, &w.ContactName,
			&w.ContactTIN, &w.ContactIDTKU, &w.Kind, &w.ObjectCode, &w.ObjectName, &w.Rate, &w.Base, &w.Amount, &w.SlipNumber, &w.SlipDate, &w.DocumentDate.Time); err != nil {
			return nil, err
		}
		w.Path = withholdingPaths[w.SourceType] + w.SourceID.String()
		out = append(out, w)
	}
	return out, rows.Err()
}

// BPPUKinds are the PPh kinds reported on the unified withholding slip
// (BPPU). PPh 21 and PPh 26 use other forms.
var BPPUKinds = map[string]bool{tax.KindPPH4_2: true, tax.KindPPH15: true, tax.KindPPH22: true, tax.KindPPH23: true}

// BPPUXML builds the Coretax e-Bupot BPPU import for the withholdings of
// month p. Validation problems are a 422 keyed by document number.
func BPPUXML(ctx context.Context, q dbx.Querier, p Period) ([]byte, int, error) {
	list, err := Withheld(ctx, q, WithholdingFilter{From: p.Start, To: p.End()})
	if err != nil {
		return nil, 0, err
	}
	var items []coretax.Withholding
	var refs []Withholding
	for _, w := range list {
		if !BPPUKinds[w.Kind] {
			continue
		}
		tin := normTIN(w.ContactTIN)
		idtku := Digits(w.ContactIDTKU)
		if idtku == "" && tin != "" {
			idtku = coretax.HeadOfficeIDTKU(tin)
		}
		doc, num := coretax.DocCommercialInvoice, w.Reference
		if w.SourceType == "expense" {
			doc = coretax.DocPaymentProof
		}
		if strings.TrimSpace(num) == "" {
			num = w.DocumentNumber
		}
		items = append(items, coretax.Withholding{
			PeriodMonth: int(p.Start.Month()), PeriodYear: p.Start.Year(),
			CounterpartTIN: tin, CounterpartIDTKU: idtku, ObjectCode: w.ObjectCode,
			TaxBase: w.Base, Rate: w.Rate, DocumentType: doc, DocumentNumber: num,
			DocumentDate: w.DocumentDate, WithholdingDate: w.Date,
		})
		refs = append(refs, w)
	}
	if len(items) == 0 {
		return nil, 0, httpjson.Conflict("nothing_to_export", "there are no PPh withholdings to export in this month")
	}
	var npwp, nitku string
	if err := q.QueryRow(ctx, `SELECT npwp, nitku FROM businesses WHERE id = $1`, tenancy.From(ctx).ID).Scan(&npwp, &nitku); err != nil {
		return nil, 0, err
	}
	wh := coretax.Taxpayer{TIN: normTIN(npwp), IDTKU: Digits(nitku)}
	if wh.IDTKU == "" && wh.TIN != "" {
		wh.IDTKU = coretax.HeadOfficeIDTKU(wh.TIN)
	}
	data, err := coretax.WithholdingsXML(wh, items)
	if err != nil {
		var ve *coretax.ValidationError
		if !errors.As(err, &ve) {
			return nil, 0, err
		}
		f := map[string]string{}
		for _, fe := range ve.Errors {
			key := strings.Replace(fe.Field, "withholder.tin", "business.npwp", 1)
			if rest, ok := strings.CutPrefix(fe.Field, "items."); ok {
				idx, tail, _ := strings.Cut(rest, ".")
				if i, err := strconv.Atoi(idx); err == nil && i < len(refs) {
					key = refs[i].DocumentNumber + "." + refs[i].Kind + "." + tail
				}
			}
			if _, ok := f[key]; !ok {
				f[key] = fe.Code
			}
		}
		return nil, 0, httpjson.Invalid(f)
	}
	return data, len(items), nil
}
