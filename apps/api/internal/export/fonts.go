package export

import "github.com/go-pdf/fpdf"

// Font families registered by LoadFonts.
const (
	FontSans = sans
	FontMono = mono
)

// LoadFonts registers Geist (FontSans, styles "" and "B") and Geist Mono
// (FontMono) on pdf, for modules that draw their own document PDFs (purchase
// orders, payment vouchers) in the same type as the reports.
func LoadFonts(pdf *fpdf.Fpdf) { loadFonts(pdf) }

// Colours of the report PDFs as RGB, for document PDFs to match.
var (
	ColorInk   = ink
	ColorMuted = muted
	ColorRule  = rule
	ColorBand  = band
)
