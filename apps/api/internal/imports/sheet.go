package imports

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// MaxRows is the most data rows one sheet may have.
const MaxRows = 10000

// Sheet is one table read from an uploaded file: an XLSX worksheet or a
// CSV file. Rows are raw cell texts (dates from XLSX come as serials).
type Sheet struct {
	File  string     `json:"file"`
	Name  string     `json:"sheet"`
	Rows  [][]string `json:"-"`
	Index int        `json:"index"` // position in the workbook (0 = first)
}

// ReadFile reads every sheet of an XLSX workbook, or a CSV file as one
// sheet. CSV may be comma, semicolon or tab separated, with or without a
// UTF-8 BOM.
func ReadFile(name string, data []byte) ([]Sheet, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".xlsx", ".xlsm":
		return readXLSX(name, data)
	case ".csv", ".txt", "":
		rows, err := readCSV(data)
		if err != nil {
			return nil, err
		}
		base := strings.TrimSuffix(path.Base(name), path.Ext(name))
		return []Sheet{{File: name, Name: base, Rows: rows}}, nil
	}
	return nil, fmt.Errorf("unsupported file type %q (use .xlsx or .csv)", path.Ext(name))
}

func readXLSX(name string, data []byte) ([]Sheet, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("not a readable XLSX file: %w", err)
	}
	defer f.Close()
	var out []Sheet
	for i, sn := range f.GetSheetList() {
		rows, err := f.GetRows(sn, excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, err
		}
		if len(rows) > MaxRows+5 {
			return nil, fmt.Errorf("sheet %q has more than %d rows", sn, MaxRows)
		}
		out = append(out, Sheet{File: name, Name: sn, Rows: rows, Index: i})
	}
	return out, nil
}

func readCSV(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		// Spreadsheet apps on Windows often save CSV as Latin-1.
		var b strings.Builder
		for _, c := range data {
			b.WriteRune(rune(c))
		}
		data = []byte(b.String())
	}
	first := string(data)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	sep := ','
	if strings.Count(first, ";") > strings.Count(first, ",") {
		sep = ';'
	}
	if strings.Count(first, "\t") > strings.Count(first, string(sep)) {
		sep = '\t'
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV: %w", err)
		}
		rows = append(rows, rec)
		if len(rows) > MaxRows+5 {
			return nil, fmt.Errorf("more than %d rows", MaxRows)
		}
	}
	return rows, nil
}

// CellRef is the spreadsheet reference of a 0-based column and 1-based row,
// e.g. (2, 5) -> "C5".
func CellRef(col, row int) string {
	name, err := excelize.ColumnNumberToName(col + 1)
	if err != nil {
		return fmt.Sprintf("R%dC%d", row, col+1)
	}
	return fmt.Sprintf("%s%d", name, row)
}

// normHeader makes headers comparable: lower case, single spaces, no spaces
// around ':' and '#', no trailing punctuation.
func normHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Join(strings.Fields(s), " ")
	s = strings.ReplaceAll(s, " :", ":")
	s = strings.ReplaceAll(s, ": ", ":")
	s = strings.TrimRight(s, " .*")
	return s
}

func cell(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func blankRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
