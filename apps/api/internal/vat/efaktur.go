package vat

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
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

// exportable reports whether a sales invoice of transactionType gets a tax
// invoice through the Coretax e-Faktur import. Combined retail sales
// (digunggung) and exports (customs document) do not.
func exportable(transactionType string) bool {
	return transactionType != "DIGUNGGUNG" && transactionType != "CTAS_EXPORT"
}

var nonDigits = regexp.MustCompile(`[^0-9]`)

// Digits strips everything but digits (NPWP, NIK and NSFP are compared this way).
func Digits(s string) string { return nonDigits.ReplaceAllString(s, "") }

// normTIN returns a 16-digit NPWP: digits only, the old 15-digit NPWP
// prefixed with 0 as Coretax does.
func normTIN(s string) string {
	d := Digits(s)
	if len(d) == 15 {
		return "0" + d
	}
	return d
}

// sellerOf returns the business as Coretax taxpayer, and issues for missing data.
func sellerOf(ctx context.Context, q dbx.Querier) (coretax.Taxpayer, []Issue) {
	b := tenancy.From(ctx)
	var npwp, nitku string
	_ = q.QueryRow(ctx, `SELECT npwp, nitku FROM businesses WHERE id = $1`, b.ID).Scan(&npwp, &nitku)
	t := coretax.Taxpayer{TIN: normTIN(npwp), IDTKU: Digits(nitku)}
	if t.IDTKU == "" && t.TIN != "" {
		t.IDTKU = coretax.HeadOfficeIDTKU(t.TIN)
	}
	var issues []Issue
	if err := coretax.ValidateTaxInvoices(t, []coretax.Invoice{{}}); err != nil {
		for _, fe := range fieldErrors(err) {
			if strings.HasPrefix(fe.Field, "seller.") {
				issues = append(issues, Issue{DocumentType: "business", Number: b.Name, Field: strings.Replace(fe.Field, "seller.tin", "npwp", 1),
					Code: fe.Code, Severity: "error", Path: "/settings/business"})
			}
		}
	}
	return t, issues
}

func fieldErrors(err error) []coretax.FieldError {
	var ve *coretax.ValidationError
	if errors.As(err, &ve) {
		return ve.Errors
	}
	return []coretax.FieldError{{Field: "", Code: err.Error()}}
}

// salesTaxInvoice is a sales invoice mapped to Coretax.
type salesTaxInvoice struct {
	ID      uuid.UUID
	Number  string
	Invoice coretax.Invoice
	// genericCode lists line indexes (in Invoice.Lines) without a goods or
	// services code (written as 000000).
	genericCode []int
}

// loadInvoices maps the given sales invoices (in date, number order) to
// Coretax tax invoices, with amounts exactly as stored on the lines.
func loadInvoices(ctx context.Context, q dbx.Querier, ids []uuid.UUID) ([]*salesTaxInvoice, error) {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `
		SELECT h.id, h.number, h.date, h.faktur_date, h.transaction_code, h.prices_include_tax,
		       h.buyer_name, h.buyer_tax_id_type, h.buyer_tax_id_number, h.buyer_nitku, h.buyer_address, h.buyer_email, c.country_code
		FROM sales_invoices h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1 AND h.id = ANY($2) ORDER BY h.date, h.number`, b.ID, ids)
	if err != nil {
		return nil, err
	}
	var out []*salesTaxInvoice
	byID := map[uuid.UUID]*salesTaxInvoice{}
	incl := map[uuid.UUID]bool{}
	for rows.Next() {
		var x salesTaxInvoice
		var date datex.Date
		var fdate *time.Time
		var code, idType, idNum, nitku, country string
		var inclusive bool
		var by coretax.Buyer
		if err := rows.Scan(&x.ID, &x.Number, &date.Time, &fdate, &code, &inclusive, &by.Name, &idType, &idNum, &nitku, &by.Address, &by.Email, &country); err != nil {
			rows.Close()
			return nil, err
		}
		if fdate != nil {
			date = datex.Of(*fdate)
		}
		by.Country = strings.ToUpper(strings.TrimSpace(country))
		switch idType {
		case "NIK":
			by.Document, by.DocumentNumber = coretax.DocNationalID, Digits(idNum)
		case "PASSPORT":
			by.Document, by.DocumentNumber = coretax.DocPassport, strings.TrimSpace(idNum)
		case "OTHER":
			by.Document, by.DocumentNumber = coretax.DocOtherID, strings.TrimSpace(idNum)
		default:
			by.Document, by.TIN, by.IDTKU = coretax.DocTIN, normTIN(idNum), Digits(nitku)
			if by.IDTKU == "" && by.TIN != "" {
				by.IDTKU = coretax.HeadOfficeIDTKU(by.TIN)
			}
		}
		x.Invoice = coretax.Invoice{Date: date, TrxCode: code, RefDesc: x.Number, Buyer: by}
		out = append(out, &x)
		byID[x.ID] = &x
		incl[x.ID] = inclusive
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	lrows, err := q.Query(ctx, `
		SELECT l.doc_id, l.description, l.qty, l.unit_price, l.net, l.dpp, l.other_dpp, l.ppn, l.ppnbm, l.taxes,
		       COALESCE(i.name, ''), COALESCE(i.coretax_code, ''), COALESCE(i.coretax_kind, ''), l.unit_id IS NOT NULL OR i.unit_id IS NOT NULL,
		       COALESCE(u.coretax_unit_code, '')
		FROM sales_invoice_lines l
		LEFT JOIN items i ON i.id = l.item_id
		LEFT JOIN units u ON u.id = COALESCE(l.unit_id, i.unit_id)
		WHERE l.business_id = $1 AND l.doc_id = ANY($2) AND l.qty > 0
		ORDER BY l.doc_id, l.line_no`, b.ID, ids)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var docID uuid.UUID
		var desc, itemName, code, kind, unitCode string
		var hasUnit bool
		var qty, price money.D
		var r tax.LineResult
		var taxes []byte
		if err := lrows.Scan(&docID, &desc, &qty, &price, &r.Net, &r.DPP, &r.OtherDPP, &r.PPN, &r.PPnBM, &taxes,
			&itemName, &code, &kind, &hasUnit, &unitCode); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(taxes, &r.Taxes)
		x := byID[docID]
		if x == nil {
			continue
		}
		k := coretax.Goods
		if kind == "service" || (kind == "" && itemName == "") {
			k = coretax.Services
		}
		name := strings.TrimSpace(desc)
		if name == "" {
			name = itemName
		}
		if unitCode == "" && !hasUnit {
			// A free-text line without a unit: "Lainnya".
			unitCode = coretax.UnitOther
		}
		if code == "" {
			x.genericCode = append(x.genericCode, len(x.Invoice.Lines))
		}
		x.Invoice.Lines = append(x.Invoice.Lines, coretax.LineFromCalc(k, code, name, unitCode, qty, price, incl[docID], r))
	}
	return out, lrows.Err()
}

// invoiceErrors maps "invoices.N.field" paths to "<invoice number>.field".
func invoiceErrors(err error, set []*salesTaxInvoice) error {
	var ve *coretax.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	f := map[string]string{}
	for _, fe := range ve.Errors {
		key := fe.Field
		if strings.HasPrefix(key, "invoices.") {
			rest := strings.TrimPrefix(key, "invoices.")
			idx, tail, _ := strings.Cut(rest, ".")
			if i, err := strconv.Atoi(idx); err == nil && i < len(set) {
				key = set[i].Number + "." + tail
			}
		}
		if _, ok := f[key]; !ok {
			f[key] = fe.Code
		}
	}
	return httpjson.Invalid(f)
}

// chunkSize is the most invoices per XML file (tests lower it).
var chunkSize = coretax.MaxInvoicesPerFile

// ExportFile is one generated download.
type ExportFile struct {
	Name        string
	ContentType string
	Data        []byte
	Count       int
}

// ExportTaxInvoices builds the Coretax e-Faktur XML for the period. With
// ids, exactly those invoices (they must belong to the business and be
// posted); otherwise every exportable posted invoice of the period with VAT,
// skipping those that already have a tax invoice number unless all is set.
// More than coretax.MaxInvoicesPerFile invoices are split into several
// files and zipped. Validation problems are a 422 keyed by invoice number.
func ExportTaxInvoices(ctx context.Context, q dbx.Querier, p Period, ids []uuid.UUID, all bool) (*ExportFile, error) {
	b := tenancy.From(ctx)
	if len(ids) == 0 {
		rows, err := q.Query(ctx, `SELECT id FROM sales_invoices h WHERE business_id = $1 AND state = 'posted' AND date BETWEEN $2 AND $3
			AND transaction_type NOT IN ('DIGUNGGUNG','CTAS_EXPORT') AND `+hasVAT("h.taxes")+` AND ($4 OR faktur_number = '')
			ORDER BY date, number`, b.ID, p.Start, p.End(), all)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, httpjson.Conflict("nothing_to_export", "there are no sales invoices with VAT to export in this period")
		}
	} else {
		var n int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE business_id = $1 AND id = ANY($2) AND state = 'posted'`, b.ID, ids).Scan(&n); err != nil {
			return nil, err
		}
		if n != len(ids) {
			return nil, httpjson.Invalid(map[string]string{"invoice_ids": "not_found"})
		}
	}
	set, err := loadInvoices(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	seller, _ := sellerOf(ctx, q)
	var chunks [][]*salesTaxInvoice
	for i := 0; i < len(set); i += chunkSize {
		chunks = append(chunks, set[i:min(i+chunkSize, len(set))])
	}
	base := "faktur_keluaran_" + p.String()
	var files []ExportFile
	for n, c := range chunks {
		invs := make([]coretax.Invoice, len(c))
		for i, x := range c {
			invs[i] = x.Invoice
		}
		data, err := coretax.TaxInvoicesXML(seller, invs)
		if err != nil {
			return nil, invoiceErrors(err, c)
		}
		name := base + ".xml"
		if len(chunks) > 1 {
			name = fmt.Sprintf("%s_%d.xml", base, n+1)
		}
		files = append(files, ExportFile{Name: name, ContentType: "application/xml", Data: data, Count: len(c)})
	}
	if len(files) == 1 {
		return &files[0], nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return &ExportFile{Name: base + ".zip", ContentType: "application/zip", Data: buf.Bytes(), Count: len(set)}, nil
}
