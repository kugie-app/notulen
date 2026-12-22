package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Document PDFs follow the Paper "InvoiceDocument" component: business logo
// and identity top left, the document title and number top right, a "bill
// to" block, a ruled line table, a right-aligned totals block, a tinted
// payment box and the "Dibuat dengan Notulen" line on plans without white
// label. Colours are Notulen's; only the logo is the business's own.

var (
	cInk    = [3]int{0x0C, 0x0A, 0x08}
	cAsh    = [3]int{0x6D, 0x6C, 0x6B}
	cFaint  = [3]int{0x9A, 0x98, 0x96}
	cBorder = [3]int{0xE5, 0xE7, 0xEB}
	cCanvas = [3]int{0xF4, 0xF2, 0xF0}
)

type pdfLine struct {
	Desc, Sub, Qty, Price, Total string
}

type pdfDoc struct {
	Lang       string
	Title      string
	Number     string
	Meta       []string // under the number, e.g. issue and due dates
	BillLabel  string
	BillName   string
	BillLines  []string
	ShowPrices bool
	Lines      []pdfLine
	Totals     [][2]string
	GrandLabel string
	GrandValue string
	PayTitle   string
	Payment    []string
	Notes      []string
	Signatures []string // signature boxes (delivery notes)
	PoweredBy  bool
	Stamp      string // e.g. LUNAS / VOID
}

type brand struct {
	Name, Legal, Address, NPWP string
	Logo                       []byte
	LogoType                   string
}

var monthsID = []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

func fmtDate(t time.Time, lang string) string {
	if t.IsZero() {
		return ""
	}
	if lang == "en" {
		return t.Format("2 Jan 2006")
	}
	return fmt.Sprintf("%d %s %d", t.Day(), monthsID[t.Month()-1], t.Year())
}

func rp(d money.D, lang string) string {
	places := int32(0)
	if !d.Equal(d.Truncate(0)) {
		places = 2
	}
	return "Rp " + export.FormatAmount(d, places, lang)
}

func qtyStr(d money.D, unit, lang string) string {
	s := export.FormatAmount(d, max(0, -d.Normalize().Exponent()), lang) // trims trailing zeros
	if unit != "" {
		s += " " + unit
	}
	return s
}

// tr picks the Indonesian or English text.
func tr(lang, id, en string) string {
	if lang == "en" {
		return en
	}
	return id
}

func npwpGroup(s string) string {
	if len(s) != 16 {
		return s
	}
	return s[0:4] + " " + s[4:8] + " " + s[8:12] + " " + s[12:16]
}

// loadBrand reads the business identity, logo and settings for documents.
func (h *handlers) loadBrand(ctx context.Context, q dbx.Querier) (brand, sqlc.Business, error) {
	b := tenancy.From(ctx)
	biz, err := sqlc.New(q).GetBusiness(ctx, b.ID)
	if err != nil {
		return brand{}, biz, err
	}
	br := brand{Name: biz.Name, Legal: biz.LegalName, NPWP: biz.Npwp}
	br.Address = strings.TrimSpace(strings.Trim(biz.Address+", "+biz.City, ", "))
	var settings struct {
		ShowLogo *bool `json:"show_logo"`
	}
	_ = json.Unmarshal(biz.InvoiceSettings, &settings)
	if biz.LogoKey != "" && h.d.Files != nil && (settings.ShowLogo == nil || *settings.ShowLogo) {
		lower := strings.ToLower(biz.LogoKey)
		typ := ""
		switch {
		case strings.HasSuffix(lower, ".png"):
			typ = "PNG"
		case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
			typ = "JPG"
		}
		if typ != "" {
			if data, err := h.d.Files.Get(ctx, biz.LogoKey); err == nil {
				br.Logo, br.LogoType = data, typ
			}
		}
	}
	return br, biz, nil
}

// renderDoc draws a document PDF.
func renderDoc(br brand, d pdfDoc) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(true)
	pdf.SetTitle(d.Title+" "+d.Number, true)
	pdf.SetCreator("Notulen", true)
	export.LoadFonts(pdf)
	if pdf.Err() {
		return nil, pdf.Error()
	}
	const m = 18.0
	pdf.SetMargins(m, m, m)
	pdf.SetAutoPageBreak(true, 22)
	pageW, pageH := pdf.GetPageSize()
	w := pageW - 2*m
	sans, mono := export.FontSans, export.FontMono
	col := func(c [3]int) { pdf.SetTextColor(c[0], c[1], c[2]) }
	pdf.SetFooterFunc(func() {
		if !d.PoweredBy {
			return
		}
		pdf.SetY(pageH - 14)
		pdf.SetFont(sans, "", 7.5)
		col(cFaint)
		pdf.CellFormat(w, 4, tr(d.Lang, "Dibuat dengan Notulen", "Made with Notulen"), "", 0, "C", false, 0, "")
	})
	pdf.AddPage()

	// Head: business on the left, title block on the right.
	top := pdf.GetY()
	y := top
	if len(br.Logo) > 0 {
		opt := fpdf.ImageOptions{ImageType: br.LogoType, ReadDpi: true}
		pdf.RegisterImageOptionsReader("logo", opt, bytes.NewReader(br.Logo))
		if !pdf.Err() {
			pdf.ImageOptions("logo", m, y, 0, 10, false, opt, 0, "")
			pdf.SetXY(m+0, y+11)
			y += 12
		} else {
			pdf.ClearError()
		}
	}
	pdf.SetXY(m, y)
	pdf.SetFont(sans, "B", 13)
	col(cInk)
	pdf.CellFormat(w*0.55, 6, br.Name, "", 2, "L", false, 0, "")
	pdf.Ln(1.5)
	pdf.SetFont(sans, "", 8)
	if br.Legal != "" && br.Legal != br.Name {
		col(cInk)
		pdf.SetFont(sans, "B", 8.5)
		pdf.CellFormat(w*0.55, 4, br.Legal, "", 2, "L", false, 0, "")
		pdf.SetFont(sans, "", 8)
	}
	col(cAsh)
	if br.Address != "" {
		pdf.MultiCell(w*0.55, 3.8, br.Address, "", "L", false)
	}
	if br.NPWP != "" {
		pdf.CellFormat(w*0.55, 3.8, "NPWP "+npwpGroup(br.NPWP), "", 2, "L", false, 0, "")
	}
	leftBottom := pdf.GetY()

	pdf.SetXY(m+w*0.5, top)
	pdf.SetFont(sans, "B", 17)
	col(cInk)
	pdf.CellFormat(w*0.5, 8, strings.ToUpper(d.Title), "", 2, "R", false, 0, "")
	pdf.SetX(m + w*0.5)
	pdf.SetFont(mono, "", 9)
	pdf.CellFormat(w*0.5, 5, d.Number, "", 2, "R", false, 0, "")
	pdf.SetFont(sans, "", 8)
	col(cAsh)
	for _, l := range d.Meta {
		pdf.SetX(m + w*0.5)
		pdf.CellFormat(w*0.5, 4, l, "", 2, "R", false, 0, "")
	}
	if d.Stamp != "" {
		pdf.SetX(m + w*0.5)
		pdf.SetFont(sans, "B", 9)
		pdf.SetTextColor(0x1E, 0x7F, 0x4B)
		if d.Stamp == "VOID" || d.Stamp == "BATAL" {
			pdf.SetTextColor(0xC2, 0x3B, 0x2B)
		}
		pdf.CellFormat(w*0.5, 6, d.Stamp, "", 2, "R", false, 0, "")
	}
	y = max(leftBottom, pdf.GetY()) + 8

	// Bill to.
	pdf.SetXY(m, y)
	pdf.SetFont(sans, "", 7)
	col(cFaint)
	pdf.CellFormat(w, 4, strings.ToUpper(d.BillLabel), "", 2, "L", false, 0, "")
	pdf.SetFont(sans, "B", 10)
	col(cInk)
	pdf.CellFormat(w, 5.5, d.BillName, "", 2, "L", false, 0, "")
	pdf.SetFont(sans, "", 8)
	col(cAsh)
	for _, l := range d.BillLines {
		if l != "" {
			pdf.MultiCell(w*0.6, 3.8, l, "", "L", false)
		}
	}
	pdf.Ln(6)

	// Lines.
	qW, pW, tW := 24.0, 32.0, 34.0
	if !d.ShowPrices {
		pW, tW = 0, 0
	}
	dW := w - qW - pW - tW
	header := func() {
		pdf.SetFont(sans, "", 7)
		col(cFaint)
		pdf.CellFormat(dW, 5, strings.ToUpper(tr(d.Lang, "Barang atau jasa", "Item or service")), "", 0, "L", false, 0, "")
		pdf.CellFormat(qW, 5, strings.ToUpper(tr(d.Lang, "Jumlah", "Qty")), "", 0, "R", false, 0, "")
		if d.ShowPrices {
			pdf.CellFormat(pW, 5, strings.ToUpper(tr(d.Lang, "Harga", "Price")), "", 0, "R", false, 0, "")
			pdf.CellFormat(tW, 5, "TOTAL", "", 0, "R", false, 0, "")
		}
		pdf.Ln(6)
		yy := pdf.GetY()
		pdf.SetDrawColor(cInk[0], cInk[1], cInk[2])
		pdf.SetLineWidth(0.4)
		pdf.Line(m, yy, m+w, yy)
		pdf.Ln(1)
	}
	header()
	for _, l := range d.Lines {
		if pdf.GetY() > pageH-40 {
			pdf.AddPage()
			header()
		}
		y0 := pdf.GetY()
		pdf.SetFont(sans, "", 9)
		col(cInk)
		pdf.SetXY(m, y0+2)
		pdf.MultiCell(dW-2, 4.4, l.Desc, "", "L", false)
		if l.Sub != "" {
			pdf.SetFont(sans, "", 7.5)
			col(cAsh)
			pdf.SetX(m)
			pdf.MultiCell(dW-2, 3.8, l.Sub, "", "L", false)
		}
		y1 := pdf.GetY()
		pdf.SetXY(m+dW, y0+2)
		pdf.SetFont(sans, "", 9)
		col(cAsh)
		pdf.CellFormat(qW, 4.4, l.Qty, "", 0, "R", false, 0, "")
		if d.ShowPrices {
			pdf.SetFont(mono, "", 8.5)
			pdf.CellFormat(pW, 4.4, l.Price, "", 0, "R", false, 0, "")
			col(cInk)
			pdf.CellFormat(tW, 4.4, l.Total, "", 0, "R", false, 0, "")
		}
		y1 = max(y1, y0+6.4) + 2
		pdf.SetDrawColor(cBorder[0], cBorder[1], cBorder[2])
		pdf.SetLineWidth(0.25)
		pdf.Line(m, y1, m+w, y1)
		pdf.SetXY(m, y1)
	}
	pdf.Ln(6)

	// Totals.
	if d.ShowPrices {
		tw := 84.0
		x := m + w - tw
		for _, t := range d.Totals {
			pdf.SetX(x)
			pdf.SetFont(sans, "", 8.5)
			col(cAsh)
			pdf.CellFormat(tw/2, 5, t[0], "", 0, "L", false, 0, "")
			pdf.SetFont(mono, "", 8.5)
			pdf.CellFormat(tw/2, 5, t[1], "", 1, "R", false, 0, "")
		}
		yy := pdf.GetY() + 1.5
		pdf.SetDrawColor(cInk[0], cInk[1], cInk[2])
		pdf.SetLineWidth(0.3)
		pdf.Line(x, yy, x+tw, yy)
		pdf.SetXY(x, yy+2)
		pdf.SetFont(sans, "B", 10.5)
		col(cInk)
		pdf.CellFormat(tw/2, 6, d.GrandLabel, "", 0, "L", false, 0, "")
		pdf.SetFont(mono, "B", 10.5)
		pdf.CellFormat(tw/2, 6, d.GrandValue, "", 1, "R", false, 0, "")
		pdf.Ln(6)
	}

	// Payment box.
	if len(d.Payment) > 0 {
		if pdf.GetY() > pageH-50 {
			pdf.AddPage()
		}
		y0 := pdf.GetY()
		h := 4.5 + 4.2*float64(len(d.Payment)) + 5
		pdf.SetFillColor(cCanvas[0], cCanvas[1], cCanvas[2])
		pdf.RoundedRect(m, y0, w, h, 2, "1234", "F")
		pdf.SetXY(m+4, y0+3)
		pdf.SetFont(sans, "B", 8.5)
		col(cInk)
		pdf.CellFormat(w-8, 4.5, d.PayTitle, "", 2, "L", false, 0, "")
		pdf.SetFont(sans, "", 8)
		col(cAsh)
		for _, l := range d.Payment {
			pdf.SetX(m + 4)
			pdf.CellFormat(w-8, 4.2, l, "", 2, "L", false, 0, "")
		}
		pdf.SetY(y0 + h + 6)
	}
	for _, n := range d.Notes {
		if strings.TrimSpace(n) == "" {
			continue
		}
		pdf.SetX(m)
		pdf.SetFont(sans, "", 8)
		col(cAsh)
		pdf.MultiCell(w, 4, n, "", "L", false)
		pdf.Ln(2)
	}
	if len(d.Signatures) > 0 {
		pdf.Ln(6)
		bw := w / float64(len(d.Signatures))
		y0 := pdf.GetY()
		for i, s := range d.Signatures {
			x := m + float64(i)*bw
			pdf.SetXY(x, y0)
			pdf.SetFont(sans, "", 8)
			col(cAsh)
			pdf.CellFormat(bw-6, 4, s, "", 0, "L", false, 0, "")
			pdf.SetDrawColor(cBorder[0], cBorder[1], cBorder[2])
			pdf.Line(x, y0+24, x+bw-10, y0+24)
		}
		pdf.SetY(y0 + 28)
	}
	if pdf.Err() {
		return nil, pdf.Error()
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writePDF(w http.ResponseWriter, number string, data []byte) error {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, export.SafeFileName(number)))
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(data)
	return err
}

// docLines converts lines for the PDF.
func docLines(ctx context.Context, q dbx.Querier, lines []Line, lang string, prices bool) []pdfLine {
	units := unitCodes(ctx, q, lines)
	out := make([]pdfLine, 0, len(lines))
	for _, l := range lines {
		pl := pdfLine{Desc: l.Description, Qty: qtyStr(l.Qty, units[nz(l.UnitID)], lang)}
		if prices {
			pl.Price = rp(l.UnitPrice, lang)
			pl.Total = rp(l.Gross.Sub(l.LineDiscount), lang)
			if l.LineDiscount.IsPositive() {
				if l.Discount.Percent.IsPositive() {
					pl.Sub = tr(lang, "Diskon ", "Discount ") + l.Discount.Percent.String() + "%"
				} else {
					pl.Sub = tr(lang, "Diskon ", "Discount ") + rp(l.LineDiscount, lang)
				}
			}
		}
		out = append(out, pl)
	}
	return out
}

// pricedTotals is the totals block for a priced document.
func pricedTotals(d *Doc, lang string) [][2]string {
	t := [][2]string{{"Subtotal", rp(d.Subtotal, lang)}}
	if d.DiscountTotal.IsPositive() {
		t = append(t, [2]string{tr(lang, "Diskon", "Discount"), "-" + rp(d.DiscountTotal, lang)})
	}
	if d.PPN.IsPositive() || d.PPnBM.IsPositive() {
		t = append(t, [2]string{"DPP", rp(d.DPP, lang)})
	}
	for _, x := range d.Taxes {
		if x.IsWithholding || x.Amount.IsZero() {
			continue
		}
		if d.TransactionCode == "04" && x.Kind == "PPN" && !x.OtherBase.Equal(x.Base) {
			t = append(t, [2]string{tr(lang, "DPP nilai lain 11/12", "Other tax base 11/12"), rp(x.OtherBase, lang)})
		}
		label := x.Code
		if x.Kind == "PPN" {
			label = "PPN " + x.Rate.String() + "%"
		}
		if x.Kind == "PPN" && (d.TransactionCode == "07" || d.TransactionCode == "08") {
			label += tr(lang, " (tidak dipungut)", " (not collected)")
		}
		t = append(t, [2]string{label, rp(x.Amount, lang)})
	}
	return t
}

func (h *handlers) docLang(ctx context.Context) string {
	if tenancy.From(ctx).Locale == "en" {
		return "en"
	}
	return "id"
}

func contactLines(ctx context.Context, q dbx.Querier, contactID uuid.UUID) []string {
	c, err := contacts.Get(ctx, q, tenancy.From(ctx).ID, contactID)
	if err != nil {
		return nil
	}
	out := []string{strings.TrimSpace(c.BillingAddress + " " + c.BillingCity + " " + c.BillingPostalCode)}
	if c.TaxIDNumber != "" {
		out = append(out, c.TaxIDType+" "+npwpGroup(c.TaxIDNumber))
	}
	return out
}

// invoicePDFBytes renders an invoice. ctx carries the business.
func (h *handlers) invoicePDFBytes(ctx context.Context, inv *Invoice) ([]byte, error) {
	q := h.d.Pool
	br, biz, err := h.loadBrand(ctx, q)
	if err != nil {
		return nil, err
	}
	lang := h.docLang(ctx)
	b := tenancy.From(ctx)
	d := pdfDoc{Lang: lang, Title: tr(lang, "Faktur", "Invoice"), Number: inv.Number, ShowPrices: true,
		Meta:      []string{tr(lang, "Terbit ", "Issued ") + fmtDate(inv.Date.Time, lang) + tr(lang, " · jatuh tempo ", " · due ") + fmtDate(inv.DueDate.Time, lang)},
		BillLabel: tr(lang, "Ditagihkan ke", "Bill to"), BillName: inv.ContactName,
		PoweredBy: !plans.For(h.d.Cfg, b).WhiteLabel}
	if inv.FakturNumber != "" {
		d.Meta = append(d.Meta, tr(lang, "Faktur pajak ", "Tax invoice ")+inv.FakturNumber)
	}
	if inv.Reference != "" {
		d.Meta = append(d.Meta, tr(lang, "Ref. ", "Ref. ")+inv.Reference)
	}
	switch inv.Status {
	case "paid":
		d.Stamp = tr(lang, "LUNAS", "PAID")
	case "void":
		d.Stamp = tr(lang, "BATAL", "VOID")
	}
	d.BillLines = []string{inv.BuyerAddress}
	if inv.BuyerTaxIDNumber != "" {
		d.BillLines = append(d.BillLines, inv.BuyerTaxIDType+" "+npwpGroup(inv.BuyerTaxIDNumber))
	}
	if inv.BuyerNITKU != "" {
		d.BillLines = append(d.BillLines, "NITKU "+inv.BuyerNITKU)
	}
	d.Lines = docLines(ctx, q, inv.Lines, lang, true)
	d.Totals = pricedTotals(&inv.Doc, lang)
	d.GrandLabel, d.GrandValue = "Total", rp(inv.Total, lang)
	if inv.PaidAmount.IsPositive() && inv.State == "posted" {
		d.Totals = append(d.Totals, [2]string{tr(lang, "Sudah dibayar", "Paid"), "-" + rp(inv.PaidAmount, lang)})
		d.GrandLabel, d.GrandValue = tr(lang, "Sisa tagihan", "Balance due"), rp(inv.Balance, lang)
	}
	settings := ParseInvoiceSettings(biz.InvoiceSettings)
	banks, err := paymentInstructions(ctx, q, b.ID, settings)
	if err != nil {
		return nil, err
	}
	if len(banks) > 0 || settings.PaymentNote != "" {
		d.PayTitle = tr(lang, "Pembayaran", "Payment")
		for _, a := range banks {
			line := tr(lang, "Transfer ke ", "Transfer to ") + a.BankName + " " + a.AccountNumber
			if a.AccountHolder != "" {
				line += tr(lang, " a.n. ", " in the name of ") + a.AccountHolder
			}
			d.Payment = append(d.Payment, line)
		}
		note := settings.PaymentNote
		if note == "" {
			note = tr(lang, "Cantumkan "+inv.Number+" di berita transfer.", "Put "+inv.Number+" in the transfer note.")
		}
		d.Payment = append(d.Payment, note)
	}
	d.Notes = []string{inv.Notes, inv.Terms}
	return renderDoc(br, d)
}

func (h *handlers) invoicePDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	inv, err := GetInvoice(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	data, err := h.invoicePDFBytes(r.Context(), inv)
	if err != nil {
		return err
	}
	return writePDF(w, inv.Number, data)
}

func (h *handlers) pricedPDF(ctx context.Context, title, number string, meta []string, d *Doc) ([]byte, error) {
	br, _, err := h.loadBrand(ctx, h.d.Pool)
	if err != nil {
		return nil, err
	}
	lang := h.docLang(ctx)
	doc := pdfDoc{Lang: lang, Title: title, Number: number, Meta: meta, ShowPrices: true,
		BillLabel: tr(lang, "Kepada", "To"), BillName: d.ContactName, BillLines: contactLines(ctx, h.d.Pool, d.ContactID),
		Lines: docLines(ctx, h.d.Pool, d.Lines, lang, true), Totals: pricedTotals(d, lang), GrandLabel: "Total", GrandValue: rp(d.Total, lang),
		Notes: []string{d.Notes, d.Terms}, PoweredBy: !plans.For(h.d.Cfg, tenancy.From(ctx)).WhiteLabel}
	return renderDoc(br, doc)
}

func (h *handlers) quotePDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	x, err := GetQuote(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	lang := h.docLang(r.Context())
	meta := []string{tr(lang, "Tanggal ", "Date ") + fmtDate(x.Date.Time, lang)}
	if !x.ExpiryDate.IsZero() {
		meta = append(meta, tr(lang, "Berlaku sampai ", "Valid until ")+fmtDate(x.ExpiryDate.Time, lang))
	}
	data, err := h.pricedPDF(r.Context(), tr(lang, "Penawaran", "Quotation"), x.Number, meta, &x.Doc)
	if err != nil {
		return err
	}
	return writePDF(w, x.Number, data)
}

func (h *handlers) orderPDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	x, err := GetOrder(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	lang := h.docLang(r.Context())
	meta := []string{tr(lang, "Tanggal ", "Date ") + fmtDate(x.Date.Time, lang)}
	if !x.ExpectedDate.IsZero() {
		meta = append(meta, tr(lang, "Perkiraan kirim ", "Expected ")+fmtDate(x.ExpectedDate.Time, lang))
	}
	data, err := h.pricedPDF(r.Context(), tr(lang, "Pesanan", "Sales order"), x.Number, meta, &x.Doc)
	if err != nil {
		return err
	}
	return writePDF(w, x.Number, data)
}

func (h *handlers) deliveryPDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	x, err := GetDelivery(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	ctx := r.Context()
	br, _, err := h.loadBrand(ctx, h.d.Pool)
	if err != nil {
		return err
	}
	lang := h.docLang(ctx)
	meta := []string{tr(lang, "Tanggal kirim ", "Ship date ") + fmtDate(x.Date.Time, lang)}
	if x.Carrier != "" {
		meta = append(meta, tr(lang, "Ekspedisi ", "Carrier ")+x.Carrier+" "+x.TrackingNumber)
	}
	if x.State == "void" {
		meta = append(meta, tr(lang, "BATAL", "VOID"))
	}
	doc := pdfDoc{Lang: lang, Title: tr(lang, "Surat jalan", "Delivery note"), Number: x.Number, Meta: meta,
		BillLabel: tr(lang, "Dikirim ke", "Ship to"), BillName: x.ContactName, BillLines: []string{x.ShippingAddress},
		Lines: docLines(ctx, h.d.Pool, x.Lines, lang, false), Notes: []string{x.Notes},
		Signatures: []string{tr(lang, "Pengirim", "Sent by"), tr(lang, "Penerima", "Received by")},
		PoweredBy:  !plans.For(h.d.Cfg, tenancy.From(ctx)).WhiteLabel}
	data, err := renderDoc(br, doc)
	if err != nil {
		return err
	}
	return writePDF(w, x.Number, data)
}

func (h *handlers) returnPDF(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	x, err := GetReturn(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	ctx := r.Context()
	br, _, err := h.loadBrand(ctx, h.d.Pool)
	if err != nil {
		return err
	}
	lang := h.docLang(ctx)
	doc := pdfDoc{Lang: lang, Title: tr(lang, "Nota kredit", "Credit note"), Number: x.Number, ShowPrices: true,
		Meta:      []string{tr(lang, "Tanggal ", "Date ") + fmtDate(x.Date.Time, lang), tr(lang, "Atas faktur ", "For invoice ") + x.InvoiceNumber},
		BillLabel: tr(lang, "Kepada", "To"), BillName: x.ContactName, BillLines: contactLines(ctx, h.d.Pool, x.ContactID),
		Lines: docLines(ctx, h.d.Pool, x.Lines, lang, true), GrandLabel: "Total", GrandValue: rp(x.Total, lang),
		Notes: []string{x.Reason}, PoweredBy: !plans.For(h.d.Cfg, tenancy.From(ctx)).WhiteLabel}
	doc.Totals = [][2]string{{"DPP", rp(x.DPP, lang)}}
	if x.PPN.IsPositive() {
		doc.Totals = append(doc.Totals, [2]string{"PPN", rp(x.PPN, lang)})
	}
	if x.PPnBM.IsPositive() {
		doc.Totals = append(doc.Totals, [2]string{"PPnBM", rp(x.PPnBM, lang)})
	}
	if x.State == "void" {
		doc.Stamp = tr(lang, "BATAL", "VOID")
	}
	data, err := renderDoc(br, doc)
	if err != nil {
		return err
	}
	return writePDF(w, x.Number, data)
}
