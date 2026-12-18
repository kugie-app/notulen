package export

import (
	"embed"
	"fmt"
	"io"

	"github.com/go-pdf/fpdf"
)

// Geist and Geist Mono are licensed under the SIL Open Font License 1.1
// (fonts/OFL.txt), which allows embedding them in documents.
//
//go:embed fonts/Geist-Regular.ttf fonts/Geist-SemiBold.ttf fonts/GeistMono-Regular.ttf fonts/GeistMono-Medium.ttf
var fontFS embed.FS

const (
	sans = "geist"
	mono = "geistmono"
)

func loadFonts(pdf *fpdf.Fpdf) {
	for _, f := range []struct{ family, style, file string }{
		{sans, "", "fonts/Geist-Regular.ttf"},
		{sans, "B", "fonts/Geist-SemiBold.ttf"},
		{mono, "", "fonts/GeistMono-Regular.ttf"},
		{mono, "B", "fonts/GeistMono-Medium.ttf"},
	} {
		b, err := fontFS.ReadFile(f.file)
		if err != nil {
			pdf.SetError(err)
			return
		}
		pdf.AddUTF8FontFromBytes(f.family, f.style, b)
	}
}

// Colours (Paper tokens: ink, muted, rule).
var (
	ink   = [3]int{0x1F, 0x23, 0x28}
	muted = [3]int{0x6B, 0x72, 0x80}
	rule  = [3]int{0xD1, 0xD5, 0xDB}
	band  = [3]int{0xF3, 0xF4, 0xF6}
)

// WritePDF writes rep as an A4 PDF: a title block with the business name,
// the column header repeated on every page, indented rows, totals under a
// rule, page numbers and the plan footer.
func WritePDF(w io.Writer, rep *Report) error {
	orient := "P"
	if rep.Landscape || len(rep.Columns) > 6 {
		orient = "L"
	}
	pdf := fpdf.New(orient, "mm", "A4", "")
	pdf.SetCompression(true)
	pdf.SetTitle(rep.Title, true)
	pdf.SetCreator("Notulen", true)
	loadFonts(pdf)
	if pdf.Err() {
		return pdf.Error()
	}
	const margin = 15.0
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AliasNbPages("{nb}")
	pageW, pageH := pdf.GetPageSize()
	avail := pageW - 2*margin
	widths := columnWidths(rep.Columns, avail)
	lang := rep.Lang
	textCol := firstTextCol(rep.Columns)

	colour := func(c [3]int) { pdf.SetTextColor(c[0], c[1], c[2]) }
	pageLabel := "Halaman"
	of := "dari"
	if lang == "en" {
		pageLabel, of = "Page", "of"
	}
	pdf.SetFooterFunc(func() {
		pdf.SetY(pageH - 10)
		pdf.SetFont(sans, "", 7.5)
		colour(muted)
		left := rep.Footer
		if !rep.GeneratedAt.IsZero() {
			ts := rep.GeneratedAt.Format("02/01/2006 15:04") + " UTC"
			if left != "" {
				left = ts + "  ·  " + left
			} else {
				left = ts
			}
		}
		pdf.CellFormat(avail/2, 4, left, "", 0, "L", false, 0, "")
		pdf.CellFormat(avail/2, 4, fmt.Sprintf("%s %d %s {nb}", pageLabel, pdf.PageNo(), of), "", 0, "R", false, 0, "")
	})

	rowH := 6.0
	drawColumnHeader := func() {
		pdf.SetFont(sans, "B", 8)
		colour(muted)
		pdf.SetFillColor(band[0], band[1], band[2])
		x := margin
		y := pdf.GetY()
		for i, c := range rep.Columns {
			align := "L"
			if c.Type == Money || c.Type == Number {
				align = "R"
			}
			pdf.SetXY(x, y)
			pdf.CellFormat(widths[i], 7, fit(pdf, c.Label, widths[i]-2), "", 0, align, true, 0, "")
			x += widths[i]
		}
		pdf.SetDrawColor(ink[0], ink[1], ink[2])
		pdf.SetLineWidth(0.3)
		pdf.Line(margin, y+7, margin+avail, y+7)
		pdf.SetXY(margin, y+8)
	}
	newPage := func() {
		pdf.AddPage()
		if pdf.PageNo() == 1 {
			pdf.SetFont(sans, "", 10)
			colour(muted)
			pdf.CellFormat(avail, 5, rep.Business, "", 1, "L", false, 0, "")
			pdf.SetFont(sans, "B", 16)
			colour(ink)
			pdf.CellFormat(avail, 9, rep.Title, "", 1, "L", false, 0, "")
			pdf.SetFont(sans, "", 9.5)
			colour(muted)
			pdf.CellFormat(avail, 5, rep.Period, "", 1, "L", false, 0, "")
			pdf.Ln(5)
		} else {
			pdf.SetFont(sans, "", 8)
			colour(muted)
			pdf.CellFormat(avail, 5, rep.Title+" · "+rep.SubtitleText(), "", 1, "L", false, 0, "")
			pdf.Ln(2)
		}
		drawColumnHeader()
	}
	newPage()

	drawRow := func(r Row, total bool) {
		if pdf.GetY()+rowH > pageH-margin-6 {
			newPage()
		}
		y := pdf.GetY()
		if total {
			pdf.SetDrawColor(ink[0], ink[1], ink[2])
			pdf.SetLineWidth(0.3)
			pdf.Line(margin, y, margin+avail, y)
		}
		bold := r.Bold || total
		x := margin
		for i, c := range rep.Columns {
			var v any
			if i < len(r.Values) {
				v = r.Values[i]
			}
			txt := display(c, v, lang)
			align := "L"
			family := sans
			size := 8.5
			if c.Type == Money || c.Type == Number {
				align, family, size = "R", mono, 8
			}
			style := ""
			if bold {
				style = "B"
			}
			pdf.SetFont(family, style, size)
			colour(ink)
			if c.Type != Money && c.Type != Number && !bold && r.Kind == KindLine {
				colour(muted)
			}
			cw := widths[i]
			pad := 0.0
			if i == textCol {
				pad = float64(r.Indent) * 4
			}
			pdf.SetXY(x+pad, y)
			pdf.CellFormat(cw-pad, rowH, fit(pdf, txt, cw-pad-1.5), "", 0, align, false, 0, "")
			x += cw
		}
		pdf.SetXY(margin, y+rowH)
		if r.Kind == KindSubtotal || r.Kind == KindTotal {
			pdf.SetDrawColor(rule[0], rule[1], rule[2])
			pdf.SetLineWidth(0.2)
			pdf.Line(margin, y+rowH, margin+avail, y+rowH)
		}
	}
	for _, r := range rep.Rows {
		drawRow(r, false)
	}
	if len(rep.Totals) > 0 {
		pdf.Ln(1)
	}
	for _, r := range rep.Totals {
		drawRow(r, true)
	}
	if len(rep.Rows) == 0 && len(rep.Totals) == 0 {
		pdf.SetFont(sans, "", 9)
		colour(muted)
		empty := "Tidak ada data untuk periode ini."
		if lang == "en" {
			empty = "No data for this period."
		}
		pdf.CellFormat(avail, 8, empty, "", 1, "L", false, 0, "")
	}
	if pdf.Err() {
		return pdf.Error()
	}
	return pdf.Output(w)
}

// columnWidths spreads avail across columns by weight: text 3 (or Width),
// money and numbers 1.4, dates 1.1.
func columnWidths(cols []Column, avail float64) []float64 {
	ws := make([]float64, len(cols))
	sum := 0.0
	for i, c := range cols {
		w := c.Width
		if w == 0 {
			switch c.Type {
			case Text:
				w = 3
			case Date:
				w = 1.1
			default:
				w = 1.4
			}
		}
		ws[i] = w
		sum += w
	}
	for i := range ws {
		ws[i] = ws[i] / sum * avail
	}
	return ws
}

// fit truncates s with an ellipsis to fit width in the current font.
func fit(pdf *fpdf.Fpdf, s string, width float64) string {
	if width <= 0 || pdf.GetStringWidth(s) <= width {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 && pdf.GetStringWidth(string(rs)+"…") > width {
		rs = rs[:len(rs)-1]
	}
	return string(rs) + "…"
}
