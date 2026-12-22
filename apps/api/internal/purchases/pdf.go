package purchases

import (
	"bytes"
	"context"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// docPDF is a one-document A4 PDF: business header, title and number, a
// party block, key/value meta, a line table and totals.
type docPDF struct {
	Lang      string
	Business  sqlc.Business
	Title     string
	Number    string
	PartyHead string
	Party     []string
	Meta      [][2]string
	Columns   []docCol
	Rows      [][]string
	Totals    [][2]string
	Notes     string
	Signature []string // signature box captions
	Footer    string
}

type docCol struct {
	Label string
	Width float64 // mm
	Right bool
}

func setColor(pdf *fpdf.Fpdf, c [3]int) { pdf.SetTextColor(c[0], c[1], c[2]) }

func (d docPDF) render() ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(true)
	pdf.SetTitle(d.Title+" "+d.Number, true)
	pdf.SetCreator("Notulen", true)
	export.LoadFonts(pdf)
	if pdf.Err() {
		return nil, pdf.Error()
	}
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 20)
	pdf.AliasNbPages("{nb}")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont(export.FontSans, "", 7)
		setColor(pdf, export.ColorMuted)
		pdf.CellFormat(90, 4, d.Footer, "", 0, "L", false, 0, "")
		pdf.CellFormat(90, 4, strconv.Itoa(pdf.PageNo())+"/{nb}", "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	// Business block.
	pdf.SetFont(export.FontSans, "B", 12)
	setColor(pdf, export.ColorInk)
	pdf.CellFormat(110, 6, d.Business.Name, "", 0, "L", false, 0, "")
	pdf.SetFont(export.FontSans, "B", 14)
	pdf.CellFormat(70, 6, d.Title, "", 1, "R", false, 0, "")
	pdf.SetFont(export.FontSans, "", 8)
	setColor(pdf, export.ColorMuted)
	left := []string{}
	for _, s := range []string{d.Business.Address, d.Business.City, d.Business.Phone, d.Business.Email} {
		if strings.TrimSpace(s) != "" {
			left = append(left, s)
		}
	}
	if d.Business.Npwp != "" {
		left = append(left, "NPWP "+d.Business.Npwp)
	}
	right := []string{d.Number}
	for i := 0; i < max(len(left), len(right)); i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		pdf.CellFormat(110, 4, l, "", 0, "L", false, 0, "")
		pdf.SetFont(export.FontMono, "", 9)
		pdf.CellFormat(70, 4, r, "", 1, "R", false, 0, "")
		pdf.SetFont(export.FontSans, "", 8)
	}
	pdf.Ln(4)
	ruleLine(pdf)
	pdf.Ln(3)
	// Party and meta side by side.
	y := pdf.GetY()
	pdf.SetFont(export.FontSans, "", 7)
	setColor(pdf, export.ColorMuted)
	pdf.CellFormat(100, 4, strings.ToUpper(d.PartyHead), "", 1, "L", false, 0, "")
	setColor(pdf, export.ColorInk)
	for i, s := range d.Party {
		if i == 0 {
			pdf.SetFont(export.FontSans, "B", 9)
		} else {
			pdf.SetFont(export.FontSans, "", 8)
		}
		pdf.MultiCell(100, 4, s, "", "L", false)
	}
	yl := pdf.GetY()
	pdf.SetY(y)
	for _, m := range d.Meta {
		pdf.SetX(120)
		pdf.SetFont(export.FontSans, "", 8)
		setColor(pdf, export.ColorMuted)
		pdf.CellFormat(30, 4.5, m[0], "", 0, "L", false, 0, "")
		pdf.SetFont(export.FontSans, "", 8)
		setColor(pdf, export.ColorInk)
		pdf.CellFormat(45, 4.5, m[1], "", 1, "R", false, 0, "")
	}
	pdf.SetY(max(yl, pdf.GetY()) + 5)
	// Lines.
	header := func() {
		pdf.SetFont(export.FontSans, "B", 8)
		pdf.SetFillColor(export.ColorBand[0], export.ColorBand[1], export.ColorBand[2])
		setColor(pdf, export.ColorInk)
		for _, c := range d.Columns {
			align := "L"
			if c.Right {
				align = "R"
			}
			pdf.CellFormat(c.Width, 6, c.Label, "", 0, align, true, 0, "")
		}
		pdf.Ln(-1)
	}
	header()
	for _, row := range d.Rows {
		if pdf.GetY() > 265 {
			pdf.AddPage()
			header()
		}
		for i, c := range d.Columns {
			align := "L"
			if c.Right {
				align = "R"
				pdf.SetFont(export.FontMono, "", 8)
			} else {
				pdf.SetFont(export.FontSans, "", 8)
			}
			text := ""
			if i < len(row) {
				text = row[i]
			}
			for pdf.GetStringWidth(text) > c.Width-1 && len(text) > 3 {
				text = text[:len(text)-4] + "..."
			}
			pdf.CellFormat(c.Width, 5.5, text, "B", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(3)
	for i, t := range d.Totals {
		style := ""
		if i == len(d.Totals)-1 {
			style = "B"
		}
		pdf.SetX(110)
		pdf.SetFont(export.FontSans, style, 9)
		pdf.CellFormat(40, 5.5, t[0], "", 0, "L", false, 0, "")
		pdf.SetFont(export.FontMono, style, 9)
		pdf.CellFormat(35, 5.5, t[1], "", 1, "R", false, 0, "")
	}
	if d.Notes != "" {
		pdf.Ln(4)
		pdf.SetFont(export.FontSans, "", 8)
		setColor(pdf, export.ColorMuted)
		pdf.MultiCell(180, 4, d.Notes, "", "L", false)
	}
	if len(d.Signature) > 0 {
		pdf.Ln(10)
		w := 180 / float64(len(d.Signature))
		pdf.SetFont(export.FontSans, "", 8)
		setColor(pdf, export.ColorInk)
		for _, s := range d.Signature {
			pdf.CellFormat(w, 4, s, "", 0, "C", false, 0, "")
		}
		pdf.Ln(20)
		for range d.Signature {
			pdf.CellFormat(w, 4, "(_______________________)", "", 0, "C", false, 0, "")
		}
		pdf.Ln(-1)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ruleLine(pdf *fpdf.Fpdf) {
	pdf.SetDrawColor(export.ColorRule[0], export.ColorRule[1], export.ColorRule[2])
	pdf.Line(15, pdf.GetY(), 195, pdf.GetY())
}

func amt(d money.D, lang string) string { return export.FormatAmount(d, 2, lang) }

func qtyText(d money.D, lang string) string {
	return export.FormatAmount(d, max(0, -d.Normalize().Exponent()), lang)
}

func businessRow(ctx context.Context, q dbx.Querier) (sqlc.Business, error) {
	return sqlc.New(q).GetBusiness(ctx, tenancy.From(ctx).ID)
}

func partyLines(c sqlc.Contact) []string {
	out := []string{c.Name}
	if c.Company != "" && c.Company != c.Name {
		out = append(out, c.Company)
	}
	for _, s := range []string{c.BillingAddress, strings.TrimSpace(c.BillingCity + " " + c.BillingPostalCode)} {
		if s != "" {
			out = append(out, s)
		}
	}
	if c.TaxIDNumber != "" {
		out = append(out, "NPWP "+c.TaxIDNumber)
	}
	return out
}

// OrderPDF renders a purchase order.
func OrderPDF(ctx context.Context, q dbx.Querier, id uuid.UUID, lang string) ([]byte, Order, error) {
	lang = langOf(ctx, lang)
	o, err := GetOrder(ctx, q, id)
	if err != nil {
		return nil, o, err
	}
	biz, err := businessRow(ctx, q)
	if err != nil {
		return nil, o, err
	}
	sup, err := supplier(ctx, q, o.SupplierID)
	if err != nil {
		return nil, o, err
	}
	meta := [][2]string{{lbl(lang, "Tanggal", "Date"), dateText(o.Date.Time)}}
	if !o.ExpectedDate.IsZero() {
		meta = append(meta, [2]string{lbl(lang, "Perkiraan tiba", "Expected"), dateText(o.ExpectedDate.Time)})
	}
	if o.SupplierRef != "" {
		meta = append(meta, [2]string{lbl(lang, "Ref. pemasok", "Supplier ref."), o.SupplierRef})
	}
	d := docPDF{Lang: lang, Business: biz, Title: lbl(lang, "PESANAN PEMBELIAN", "PURCHASE ORDER"), Number: o.Number,
		PartyHead: lbl(lang, "Kepada", "To"), Party: partyLines(sup), Meta: meta, Notes: o.Memo, Footer: app.Footer(tenancy.From(ctx)),
		Columns: []docCol{{lbl(lang, "Barang / jasa", "Item"), 78, false}, {lbl(lang, "Kuantitas", "Qty"), 22, true},
			{lbl(lang, "Harga", "Price"), 30, true}, {lbl(lang, "Diskon", "Discount"), 20, true}, {lbl(lang, "Jumlah", "Amount"), 30, true}},
		Signature: []string{lbl(lang, "Disetujui oleh", "Approved by")}}
	for _, l := range o.Lines {
		disc := ""
		if !l.Discount.Percent.IsZero() {
			disc = qtyText(l.Discount.Percent, lang) + "%"
		} else if !l.Discount.Amount.IsZero() {
			disc = amt(l.Discount.Amount, lang)
		}
		d.Rows = append(d.Rows, []string{l.Description, qtyText(l.Qty, lang), amt(l.UnitPrice, lang), disc, amt(money.Round2(l.Qty.Mul(l.UnitPrice)), lang)})
	}
	d.Totals = append(d.Totals, [2]string{"Subtotal", amt(o.Subtotal, lang)})
	if o.DiscountTotal.IsPositive() {
		d.Totals = append(d.Totals, [2]string{lbl(lang, "Diskon", "Discount"), amt(o.DiscountTotal.Neg(), lang)})
	}
	d.Totals = append(d.Totals, [2]string{"DPP", amt(o.DPP, lang)})
	if o.PPN.IsPositive() {
		d.Totals = append(d.Totals, [2]string{"PPN", amt(o.PPN, lang)})
	}
	if o.PPnBM.IsPositive() {
		d.Totals = append(d.Totals, [2]string{"PPnBM", amt(o.PPnBM, lang)})
	}
	d.Totals = append(d.Totals, [2]string{"Total", amt(o.Total, lang)})
	b, err := d.render()
	return b, o, err
}

// PaymentVoucherPDF renders a payment voucher (bukti kas keluar).
func PaymentVoucherPDF(ctx context.Context, q dbx.Querier, id uuid.UUID, lang string) ([]byte, Payment, error) {
	lang = langOf(ctx, lang)
	p, err := GetPayment(ctx, q, id)
	if err != nil {
		return nil, p, err
	}
	biz, err := businessRow(ctx, q)
	if err != nil {
		return nil, p, err
	}
	sup, err := supplier(ctx, q, p.SupplierID)
	if err != nil {
		return nil, p, err
	}
	acct, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: p.AccountID})
	if err != nil {
		return nil, p, err
	}
	meta := [][2]string{{lbl(lang, "Tanggal", "Date"), dateText(p.Date.Time)}, {lbl(lang, "Dibayar dari", "Paid from"), acct.Code + " " + acct.Name},
		{lbl(lang, "Metode", "Method"), p.Method}}
	if p.GiroNumber != "" {
		meta = append(meta, [2]string{lbl(lang, "No. giro/cek", "Giro/cheque no."), p.GiroNumber})
		if !p.GiroDueDate.IsZero() {
			meta = append(meta, [2]string{lbl(lang, "Jatuh tempo giro", "Giro due"), dateText(p.GiroDueDate.Time)})
		}
	}
	if p.Reference != "" {
		meta = append(meta, [2]string{"Ref.", p.Reference})
	}
	d := docPDF{Lang: lang, Business: biz, Title: lbl(lang, "BUKTI KAS KELUAR", "PAYMENT VOUCHER"), Number: p.Number,
		PartyHead: lbl(lang, "Dibayar kepada", "Paid to"), Party: partyLines(sup), Meta: meta, Notes: p.Memo, Footer: app.Footer(tenancy.From(ctx)),
		Columns:   []docCol{{lbl(lang, "Tagihan", "Bill"), 90, false}, {lbl(lang, "Potongan", "Discount"), 40, true}, {lbl(lang, "Dibayar", "Paid"), 50, true}},
		Signature: []string{lbl(lang, "Dibuat oleh", "Prepared by"), lbl(lang, "Disetujui oleh", "Approved by"), lbl(lang, "Diterima oleh", "Received by")}}
	for _, a := range p.Allocations {
		d.Rows = append(d.Rows, []string{a.BillNumber, amt(a.Discount, lang), amt(a.Amount, lang)})
	}
	for _, a := range p.Allocations {
		for _, w := range a.Withholdings {
			d.Rows = append(d.Rows, []string{lbl(lang, "PPh dipotong ", "Income tax withheld ") + w.ObjectCode + " (" + a.BillNumber + ") Rp" + amt(w.Amount, lang), "", ""})
		}
	}
	if p.Overpayment.IsPositive() {
		d.Rows = append(d.Rows, []string{lbl(lang, "Uang muka / lebih bayar", "Down payment / overpayment"), "", amt(p.Overpayment, lang)})
	}
	if p.BankCharges.IsPositive() {
		d.Totals = append(d.Totals, [2]string{lbl(lang, "Biaya bank", "Bank charges"), amt(p.BankCharges, lang)})
	}
	d.Totals = append(d.Totals, [2]string{"Total", amt(p.Amount.Add(p.BankCharges), lang)})
	b, err := d.render()
	return b, p, err
}
