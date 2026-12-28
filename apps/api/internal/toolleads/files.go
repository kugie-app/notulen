package toolleads

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
)

// MaxFile is the largest PDF or XLSX accepted.
const MaxFile = 2 << 20

const (
	pdfType  = "application/pdf"
	xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
)

// Any file we accept goes out from our mail domain, so the content decides
// what it is, never the declared type or name.

func isPDF(b []byte) bool { return bytes.HasPrefix(b, []byte("%PDF-")) }

// isPlainXLSX reports whether b is an Excel workbook without macros.
func isPlainXLSX(b []byte) bool {
	if !bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return false
	}
	workbook, types := false, false
	for _, f := range zr.File {
		name := strings.TrimPrefix(strings.ToLower(strings.ReplaceAll(f.Name, `\`, "/")), "/")
		switch {
		case name == "xl/workbook.xml":
			workbook = true
		case name == "[content_types].xml":
			if types || !plainContentTypes(f) {
				return false
			}
			types = true
		case strings.Contains(name, "vbaproject"), strings.HasPrefix(name, "xl/macrosheets/"),
			strings.HasPrefix(name, "xl/activex/"), strings.HasPrefix(name, "xl/embeddings/"):
			return false
		}
	}
	return workbook && types
}

// plainContentTypes reports whether the package declares no macro parts,
// whatever those parts are called.
func plainContentTypes(f *zip.File) bool {
	const limit = 1 << 20
	r, err := f.Open()
	if err != nil {
		return false
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(b) > limit {
		return false
	}
	low := bytes.ToLower(b)
	return !bytes.Contains(low, []byte("macro")) && !bytes.Contains(low, []byte("vbaproject"))
}
