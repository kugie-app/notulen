// Package vat is Notulen's tax output side (PRO-1998, PRO-1997): the monthly
// VAT worksheet (SPT Masa PPN) with its Coretax e-Faktur export and period
// lock, recording Coretax's tax invoice numbers (NSFP) back on sales
// invoices, reconciling the input VAT list downloaded from Coretax, and the
// PPh withholding list with its e-Bupot (BPPU) export.
//
// The worksheet is computed on demand from posted documents; closing a
// period stores a snapshot in vat_periods and tax-locks the month: VAT
// documents dated in it cannot be created, edited or voided until an owner
// or admin reopens it (CheckOpen on save, a ledger reversal hook for edits
// and voids).
//
// This package reads the sales, purchases and expenses tables directly and
// never imports those packages, so they can call CheckOpen.
package vat

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Period is a VAT period (one calendar month).
type Period struct {
	Start time.Time // first day, UTC
}

// ParsePeriod reads "YYYY-MM".
func ParsePeriod(s string) (Period, bool) {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return Period{}, false
	}
	return Period{Start: t}, true
}

// End is the last day of the period.
func (p Period) End() time.Time { return p.Start.AddDate(0, 1, -1) }

// String is "YYYY-MM".
func (p Period) String() string { return p.Start.Format("2006-01") }

// CodeTotal is the VAT of one transaction code.
type CodeTotal struct {
	Code     string  `json:"code"`
	Label    string  `json:"label"`
	Count    int     `json:"count"`
	DPP      money.D `json:"dpp"`
	OtherDPP money.D `json:"other_dpp"`
	PPN      money.D `json:"ppn"`
	PPnBM    money.D `json:"ppnbm"`
	// Payable is false for codes whose PPN the seller does not pay itself:
	// 02 and 03 (collected by a government VAT collector) and 07 and 08
	// (not collected / exempt). Their PPN is reported but not in the net.
	Payable bool `json:"payable"`
}

// Side is the output or input half of the worksheet.
type Side struct {
	ByCode []CodeTotal `json:"by_code"`
	// Gross totals of the period's invoices or bills, before returns.
	DPP   money.D `json:"dpp"`
	PPN   money.D `json:"ppn"`
	PPnBM money.D `json:"ppnbm"`
	// Returns in the period (reductions).
	ReturnDPP   money.D `json:"return_dpp"`
	ReturnPPN   money.D `json:"return_ppn"`
	ReturnPPnBM money.D `json:"return_ppnbm"`
	// Output: PPN payable (payable codes, net of returns).
	// Input: creditable PPN net of returns.
	NetPPN money.D `json:"net_ppn"`
	// Input only: PPN that is not creditable (cost), net of returns.
	NonCreditablePPN money.D `json:"non_creditable_ppn"`
}

// Doc is one document on the worksheet.
type Doc struct {
	Type        string     `json:"type"` // sales_invoice, sales_return, purchase_bill, purchase_return, expense
	ID          uuid.UUID  `json:"id"`
	Number      string     `json:"number"`
	Date        datex.Date `json:"date"`
	ContactID   *uuid.UUID `json:"contact_id"`
	ContactName string     `json:"contact_name"`
	TaxID       string     `json:"tax_id"` // counterpart NPWP/NIK
	NSFP        string     `json:"nsfp"`   // tax invoice number
	Code        string     `json:"code"`   // transaction code
	DPP         money.D    `json:"dpp"`
	OtherDPP    money.D    `json:"other_dpp"`
	PPN         money.D    `json:"ppn"`
	PPnBM       money.D    `json:"ppnbm"`
	// Creditable PPN of an input document (0 for output documents).
	CreditablePPN money.D `json:"creditable_ppn"`
	// Sign is -1 for returns (they reduce the side).
	Sign int    `json:"sign"`
	Path string `json:"path"`

	transactionType string
}

// Issue is missing or invalid data that would stop a Coretax import or an
// input VAT credit, with enough to deep-link to the document.
type Issue struct {
	DocumentType string     `json:"document_type"`
	DocumentID   *uuid.UUID `json:"document_id,omitempty"`
	Number       string     `json:"number"`
	Field        string     `json:"field"`
	Code         string     `json:"code"`
	Severity     string     `json:"severity"` // error, warning
	Path         string     `json:"path"`
}

// Worksheet is the monthly VAT computation.
type Worksheet struct {
	Period     string     `json:"period"`
	From       datex.Date `json:"from"`
	To         datex.Date `json:"to"`
	Status     string     `json:"status"` // open, reported
	Number     string     `json:"number,omitempty"`
	ReportedAt *time.Time `json:"reported_at,omitempty"`
	Output     Side       `json:"output"`
	Input      Side       `json:"input"`
	// NetPPN is output PPN payable minus creditable input PPN.
	NetPPN money.D `json:"net_ppn"`
	// Result: kurang_bayar (pay), lebih_bayar (overpaid, carry forward or refund), nihil.
	Result     string  `json:"result"`
	OutputDocs []Doc   `json:"output_documents"`
	InputDocs  []Doc   `json:"input_documents"`
	Issues     []Issue `json:"issues"`
}

// payable reports whether the seller pays the PPN of a transaction code.
func payable(code string) bool {
	switch code {
	case "02", "03", "07", "08":
		return false
	}
	return true
}

func codeLabel(code string) string {
	if c, ok := tax.TransactionCodeByCode(code); ok {
		return c.Label
	}
	return ""
}

// hasVAT is a SQL condition on a taxes jsonb column: the document carries PPN or PPnBM.
func hasVAT(col string) string {
	return `EXISTS (SELECT 1 FROM jsonb_array_elements(` + col + `) t WHERE t->>'kind' IN ('PPN','PPNBM'))`
}

// Compute builds the worksheet for p for the business in ctx.
func Compute(ctx context.Context, q dbx.Querier, p Period) (*Worksheet, error) {
	b := tenancy.From(ctx)
	from, to := p.Start, p.End()
	ws := &Worksheet{Period: p.String(), From: datex.Of(from), To: datex.Of(to), Status: "open",
		OutputDocs: []Doc{}, InputDocs: []Doc{}, Issues: []Issue{}}
	if err := q.QueryRow(ctx, `SELECT number, status, reported_at FROM vat_periods WHERE business_id = $1 AND period = $2`, b.ID, from).
		Scan(&ws.Number, &ws.Status, &ws.ReportedAt); err != nil && !dbx.IsNoRows(err) {
		return nil, err
	}

	// Output: posted sales invoices carrying VAT, and their returns.
	out, err := scanDocs(ctx, q, "sales_invoice", `
		SELECT h.id, h.number, h.date, h.contact_id, c.name, h.buyer_tax_id_number, h.faktur_number, h.transaction_code,
		       h.dpp, h.other_dpp, h.ppn, h.ppnbm, 0::numeric, h.transaction_type
		FROM sales_invoices h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1 AND h.state = 'posted' AND h.date BETWEEN $2 AND $3 AND `+hasVAT("h.taxes")+`
		ORDER BY h.date, h.number`, b.ID, from, to)
	if err != nil {
		return nil, err
	}
	rets, err := scanDocs(ctx, q, "sales_return", `
		SELECT r.id, r.number, r.date, r.contact_id, c.name, h.buyer_tax_id_number, h.faktur_number, h.transaction_code,
		       r.dpp, r.dpp, r.ppn, r.ppnbm, 0::numeric, h.transaction_type
		FROM sales_returns r JOIN sales_invoices h ON h.id = r.invoice_id JOIN contacts c ON c.id = r.contact_id
		WHERE r.business_id = $1 AND r.state = 'posted' AND r.date BETWEEN $2 AND $3 AND (r.ppn <> 0 OR r.ppnbm <> 0)
		ORDER BY r.date, r.number`, b.ID, from, to)
	if err != nil {
		return nil, err
	}
	ws.OutputDocs = append(out, rets...)
	ws.Output = summarise(ws.OutputDocs, true)

	// Input: bills, expenses and purchase returns carrying VAT.
	bills, err := scanDocs(ctx, q, "purchase_bill", `
		SELECT x.id, x.number, x.date, x.supplier_id, c.name, c.tax_id_number, x.tax_invoice_number, x.transaction_code,
		       x.dpp, x.other_dpp, x.ppn, x.ppnbm,
		       CASE WHEN x.ppn_creditable AND x.transaction_type NOT IN ('NON_CREDITABLE','DIGUNGGUNG') THEN x.ppn ELSE 0 END,
		       x.transaction_type
		FROM purchase_bills x JOIN contacts c ON c.id = x.supplier_id
		WHERE x.business_id = $1 AND x.status <> 'void' AND x.date BETWEEN $2 AND $3 AND (x.ppn <> 0 OR x.ppnbm <> 0)
		ORDER BY x.date, x.number`, b.ID, from, to)
	if err != nil {
		return nil, err
	}
	exps, err := scanDocs(ctx, q, "expense", `
		SELECT e.id, e.number, e.date, e.contact_id, COALESCE(c.name, ''), COALESCE(c.tax_id_number, ''), '', e.transaction_code,
		       COALESCE((SELECT sum(l.dpp) FROM expense_lines l WHERE l.expense_id = e.id AND l.ppn <> 0), 0),
		       COALESCE((SELECT sum(l.dpp) FROM expense_lines l WHERE l.expense_id = e.id AND l.ppn <> 0), 0),
		       e.ppn, 0::numeric,
		       COALESCE((SELECT sum(l.ppn) FROM expense_lines l WHERE l.expense_id = e.id AND l.ppn_creditable), 0),
		       ''
		FROM expenses e LEFT JOIN contacts c ON c.id = e.contact_id
		WHERE e.business_id = $1 AND e.status <> 'void' AND e.date BETWEEN $2 AND $3 AND e.ppn <> 0
		ORDER BY e.date, e.number`, b.ID, from, to)
	if err != nil {
		return nil, err
	}
	prets, err := scanDocs(ctx, q, "purchase_return", `
		SELECT r.id, r.number, r.date, r.supplier_id, c.name, c.tax_id_number, x.tax_invoice_number, x.transaction_code,
		       r.dpp, r.dpp, r.ppn, 0::numeric,
		       CASE WHEN x.ppn_creditable AND x.transaction_type NOT IN ('NON_CREDITABLE','DIGUNGGUNG') THEN r.ppn ELSE 0 END,
		       x.transaction_type
		FROM purchase_returns r JOIN purchase_bills x ON x.id = r.bill_id JOIN contacts c ON c.id = r.supplier_id
		WHERE r.business_id = $1 AND r.status <> 'void' AND r.date BETWEEN $2 AND $3 AND r.ppn <> 0
		ORDER BY r.date, r.number`, b.ID, from, to)
	if err != nil {
		return nil, err
	}
	ws.InputDocs = append(append(bills, exps...), prets...)
	ws.Input = summarise(ws.InputDocs, false)

	ws.NetPPN = ws.Output.NetPPN.Sub(ws.Input.NetPPN)
	switch {
	case ws.NetPPN.IsPositive():
		ws.Result = "kurang_bayar"
	case ws.NetPPN.IsNegative():
		ws.Result = "lebih_bayar"
	default:
		ws.Result = "nihil"
	}

	issues, err := validate(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	ws.Issues = issues
	return ws, nil
}

var docPaths = map[string]string{
	"sales_invoice":   "/sales/invoices/",
	"sales_return":    "/sales/returns/",
	"purchase_bill":   "/purchases/bills/",
	"purchase_return": "/purchases/returns/",
	"expense":         "/expenses/",
}

func scanDocs(ctx context.Context, q dbx.Querier, typ, sql string, args ...any) ([]Doc, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("vat: %s: %w", typ, err)
	}
	defer rows.Close()
	out := []Doc{}
	for rows.Next() {
		d := Doc{Type: typ, Sign: 1}
		if strings.HasSuffix(typ, "_return") {
			d.Sign = -1
		}
		if err := rows.Scan(&d.ID, &d.Number, &d.Date.Time, &d.ContactID, &d.ContactName, &d.TaxID, &d.NSFP, &d.Code,
			&d.DPP, &d.OtherDPP, &d.PPN, &d.PPnBM, &d.CreditablePPN, &d.transactionType); err != nil {
			return nil, err
		}
		d.Path = docPaths[typ] + d.ID.String()
		out = append(out, d)
	}
	return out, rows.Err()
}

// summarise totals docs. Returns (Sign -1) reduce the totals.
func summarise(docs []Doc, output bool) Side {
	s := Side{DPP: money.Zero, PPN: money.Zero, PPnBM: money.Zero, ReturnDPP: money.Zero, ReturnPPN: money.Zero,
		ReturnPPnBM: money.Zero, NetPPN: money.Zero, NonCreditablePPN: money.Zero, ByCode: []CodeTotal{}}
	byCode := map[string]*CodeTotal{}
	for _, d := range docs {
		ct, ok := byCode[d.Code]
		if !ok {
			ct = &CodeTotal{Code: d.Code, Label: codeLabel(d.Code), DPP: money.Zero, OtherDPP: money.Zero, PPN: money.Zero, PPnBM: money.Zero, Payable: !output || payable(d.Code)}
			byCode[d.Code] = ct
		}
		sign := decimal.NewFromInt(1)
		if d.Sign < 0 {
			sign = sign.Neg()
			s.ReturnDPP = s.ReturnDPP.Add(d.DPP)
			s.ReturnPPN = s.ReturnPPN.Add(d.PPN)
			s.ReturnPPnBM = s.ReturnPPnBM.Add(d.PPnBM)
		} else {
			ct.Count++
			s.DPP = s.DPP.Add(d.DPP)
			s.PPN = s.PPN.Add(d.PPN)
			s.PPnBM = s.PPnBM.Add(d.PPnBM)
		}
		ct.DPP = ct.DPP.Add(d.DPP.Mul(sign))
		ct.OtherDPP = ct.OtherDPP.Add(d.OtherDPP.Mul(sign))
		ct.PPN = ct.PPN.Add(d.PPN.Mul(sign))
		ct.PPnBM = ct.PPnBM.Add(d.PPnBM.Mul(sign))
		if output {
			if payable(d.Code) {
				s.NetPPN = s.NetPPN.Add(d.PPN.Mul(sign))
			}
		} else {
			s.NetPPN = s.NetPPN.Add(d.CreditablePPN.Mul(sign))
			s.NonCreditablePPN = s.NonCreditablePPN.Add(d.PPN.Sub(d.CreditablePPN).Mul(sign))
		}
	}
	keys := make([]string, 0, len(byCode))
	for k := range byCode {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s.ByCode = append(s.ByCode, *byCode[k])
	}
	return s
}

// validate lists the issues of the worksheet's documents.
func validate(ctx context.Context, q dbx.Querier, ws *Worksheet) ([]Issue, error) {
	issues := []Issue{}
	var ids []uuid.UUID
	for _, d := range ws.OutputDocs {
		if d.Type == "sales_invoice" && exportable(d.transactionType) {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) > 0 {
		set, err := loadInvoices(ctx, q, ids)
		if err != nil {
			return nil, err
		}
		seller, sellerErrs := sellerOf(ctx, q)
		issues = append(issues, sellerErrs...)
		_ = seller
		for _, x := range set {
			id := x.ID
			path := docPaths["sales_invoice"] + id.String()
			if err := x.Invoice.Validate(); err != nil {
				for _, fe := range fieldErrors(err) {
					issues = append(issues, Issue{DocumentType: "sales_invoice", DocumentID: &id, Number: x.Number, Field: fe.Field, Code: fe.Code, Severity: "error", Path: path})
				}
			}
			for _, li := range x.genericCode {
				issues = append(issues, Issue{DocumentType: "sales_invoice", DocumentID: &id, Number: x.Number,
					Field: fmt.Sprintf("lines.%d.code", li), Code: "coretax_code_missing", Severity: "warning", Path: path})
			}
		}
	}
	for _, d := range ws.InputDocs {
		if d.Type != "purchase_bill" {
			continue
		}
		id := d.ID
		if d.CreditablePPN.IsPositive() && strings.TrimSpace(d.NSFP) == "" {
			issues = append(issues, Issue{DocumentType: d.Type, DocumentID: &id, Number: d.Number, Field: "tax_invoice_number", Code: "nsfp_missing", Severity: "error", Path: d.Path})
		}
		if d.CreditablePPN.IsPositive() && strings.TrimSpace(d.TaxID) == "" {
			issues = append(issues, Issue{DocumentType: d.Type, DocumentID: &id, Number: d.Number, Field: "supplier.tax_id_number", Code: "supplier_npwp_missing", Severity: "warning", Path: d.Path})
		}
	}
	return issues, nil
}

// Snapshot is what closing a period stores.
func (ws *Worksheet) Snapshot() []byte {
	b, _ := json.Marshal(map[string]any{"output": ws.Output, "input": ws.Input, "net_ppn": ws.NetPPN, "result": ws.Result,
		"output_documents": len(ws.OutputDocs), "input_documents": len(ws.InputDocs)})
	return b
}
