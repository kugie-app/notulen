package export

import (
	"fmt"
	"io"
	"strings"

	"github.com/xuri/excelize/v2"
)

// MoneyFormat is the XLSX number format for money cells. Excel shows the
// separators of the reader's locale, so Indonesian Excel shows 1.234.567,00.
const MoneyFormat = "#,##0.00;-#,##0.00"

// headerRows is the number of rows above the column header (business,
// title, period, blank).
const headerRows = 4

// WriteXLSX writes rep as a single-sheet workbook: a title block, a bold
// frozen header row, numeric money cells formatted #,##0.00, indented
// labels, bold subtotal rows and the totals at the bottom.
func WriteXLSX(w io.Writer, rep *Report) error {
	f := excelize.NewFile()
	defer f.Close()
	sheet := sheetName(rep.Title)
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return err
	}
	st := &xlsxStyles{f: f, cache: map[string]int{}}

	set := func(cell string, v any, style int) error {
		if err := f.SetCellValue(sheet, cell, v); err != nil {
			return err
		}
		return f.SetCellStyle(sheet, cell, cell, style)
	}
	titleStyle, err := st.get("title", Text, true, 0, false)
	if err != nil {
		return err
	}
	plainStyle, _ := st.get("plain", Text, false, 0, false)
	if err := set("A1", rep.Business, plainStyle); err != nil {
		return err
	}
	if err := set("A2", rep.Title, titleStyle); err != nil {
		return err
	}
	if err := set("A3", rep.Period, plainStyle); err != nil {
		return err
	}

	headRow := headerRows + 1
	for i, c := range rep.Columns {
		cell, _ := excelize.CoordinatesToCellName(i+1, headRow)
		s, err := st.get("head", c.Type, true, 0, true)
		if err != nil {
			return err
		}
		if err := set(cell, c.Label, s); err != nil {
			return err
		}
		col, _ := excelize.ColumnNumberToName(i + 1)
		width := 18.0
		switch c.Type {
		case Text:
			width = 14
			if i == firstTextCol(rep.Columns) || c.Width >= 3 {
				width = 44
			}
		case Date:
			width = 12
		}
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}

	rowNo := headRow
	write := func(r Row, total bool) error {
		rowNo++
		for i, c := range rep.Columns {
			if i >= len(r.Values) || r.Values[i] == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(i+1, rowNo)
			indent := 0
			if i == firstTextCol(rep.Columns) {
				indent = r.Indent
			}
			s, err := st.get("cell", c.Type, r.Bold || total, indent, total)
			if err != nil {
				return err
			}
			v := r.Values[i]
			if d, ok := asDecimal(v); ok {
				// Written from the decimal's string so no float64 rounding.
				if err := f.SetCellDefault(sheet, cell, d.String()); err != nil {
					return err
				}
			} else if t, ok := asTime(v); ok {
				if err := f.SetCellValue(sheet, cell, t); err != nil {
					return err
				}
			} else if err := f.SetCellValue(sheet, cell, fmt.Sprint(v)); err != nil {
				return err
			}
			if err := f.SetCellStyle(sheet, cell, cell, s); err != nil {
				return err
			}
		}
		return nil
	}
	for _, r := range rep.Rows {
		if err := write(r, false); err != nil {
			return err
		}
	}
	for _, r := range rep.Totals {
		if err := write(r, true); err != nil {
			return err
		}
	}
	if rep.Footer != "" {
		rowNo += 2
		cell, _ := excelize.CoordinatesToCellName(1, rowNo)
		if err := set(cell, rep.Footer, plainStyle); err != nil {
			return err
		}
	}
	top, _ := excelize.CoordinatesToCellName(1, headRow+1)
	if err := f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: headRow, TopLeftCell: top, ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	_ = f.SetDocProps(&excelize.DocProperties{Title: rep.Title, Creator: "Notulen"})
	return f.Write(w)
}

func firstTextCol(cols []Column) int {
	best, idx := -1.0, 0
	for i, c := range cols {
		if c.Type != Text {
			continue
		}
		w := c.Width
		if w == 0 {
			w = 3
		}
		if w > best {
			best, idx = w, i
		}
	}
	return idx
}

type xlsxStyles struct {
	f     *excelize.File
	cache map[string]int
}

func (s *xlsxStyles) get(kind string, t ColType, bold bool, indent int, topBorder bool) (int, error) {
	key := fmt.Sprintf("%s|%s|%v|%d|%v", kind, t, bold, indent, topBorder)
	if id, ok := s.cache[key]; ok {
		return id, nil
	}
	style := &excelize.Style{Font: &excelize.Font{Bold: bold, Size: 10}}
	if kind == "title" {
		style.Font.Size = 14
	}
	align := &excelize.Alignment{Vertical: "center"}
	switch t {
	case Money:
		f := MoneyFormat
		style.CustomNumFmt = &f
		align.Horizontal = "right"
	case Number:
		f := "#,##0.####"
		style.CustomNumFmt = &f
		align.Horizontal = "right"
	case Date:
		f := "dd/mm/yyyy"
		style.CustomNumFmt = &f
	}
	if indent > 0 {
		align.Indent = indent
	}
	style.Alignment = align
	if kind == "head" {
		style.Border = []excelize.Border{{Type: "bottom", Color: "1F2328", Style: 1}}
		style.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F3F4F6"}}
	} else if topBorder {
		style.Border = []excelize.Border{{Type: "top", Color: "1F2328", Style: 1}}
	}
	id, err := s.f.NewStyle(style)
	if err != nil {
		return 0, err
	}
	s.cache[key] = id
	return id, nil
}

// sheetName makes a valid sheet name (max 31 chars, no []:*?/\).
func sheetName(title string) string {
	r := strings.NewReplacer("[", "(", "]", ")", ":", " ", "*", " ", "?", " ", "/", "-", "\\", "-")
	s := strings.TrimSpace(r.Replace(title))
	if s == "" {
		s = "Report"
	}
	if rs := []rune(s); len(rs) > 31 {
		s = string(rs[:31])
	}
	return s
}
