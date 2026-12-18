package export

import "github.com/go-pdf/fpdf"

// Font families registered by LoadFonts, for modules that draw their own
// PDF documents (invoices, delivery notes) in the same type as reports.
const (
	FontSans = sans
	FontMono = mono
)

// LoadFonts registers Geist and Geist Mono (regular and bold) on pdf.
func LoadFonts(pdf *fpdf.Fpdf) { loadFonts(pdf) }
