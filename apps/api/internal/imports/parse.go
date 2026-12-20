package imports

import (
	"fmt"
	"sort"
	"strings"
)

// Issue is a problem found in a file, located by sheet, row and cell (e.g.
// "C5") where possible.
type Issue struct {
	Level   string `json:"level"` // error, warning, info
	File    string `json:"file,omitempty"`
	Sheet   string `json:"sheet"`
	Row     int    `json:"row"`
	Cell    string `json:"cell"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// val is one cell's text with its reference.
type val struct {
	V   string
	Ref string
}

// Part is one line (item or expense) of a document record.
type Part struct {
	Row int
	F   map[string]val
}

// Record is one thing to create: a master row or a whole document with its
// lines.
type Record struct {
	Entity   string
	File     string
	Sheet    string
	Row      int // first sheet row (1-based)
	FirstRef string
	F        map[string]val
	Lines    []Part
	Expenses []Part
	Spec     *Spec
}

func (r *Record) get(f string) string { return r.F[f].V }

// ref returns the cell of field f, or the record's first cell.
func (r *Record) ref(f string) string {
	if v, ok := r.F[f]; ok && v.Ref != "" {
		return v.Ref
	}
	return r.FirstRef
}

// Assignment says how one sheet of an upload is read. It is stored in
// imports.sheets and can be changed through PUT /imports/{id}/mapping.
type Assignment struct {
	FileNo int    `json:"file_no"`
	File   string `json:"file"`
	Sheet  string `json:"sheet"`
	SpecID string `json:"spec_id,omitempty"`
	Entity string `json:"entity"` // "" = skip this sheet
	Layout string `json:"layout,omitempty"`
	// Columns overrides the column of a field: field -> header text (or a
	// column letter like "C"). Line fields are written "line.qty", expense
	// fields "expense.amount".
	Columns map[string]string `json:"columns,omitempty"`
	// Matched is filled on detection: field -> header found.
	Matched   map[string]string `json:"matched,omitempty"`
	Headers   []string          `json:"headers,omitempty"`
	DateOrder string            `json:"date_order,omitempty"` // dmy (default), mdy, or ymd when every date is ISO
	Rows      int               `json:"rows"`
}

// colIndex maps a normalized header to its column.
type colIndex map[string]int

func indexHeaders(row []string) colIndex {
	ix := colIndex{}
	for i, h := range row {
		n := normHeader(h)
		if n == "" {
			continue
		}
		if _, dup := ix[n]; !dup {
			ix[n] = i
		}
	}
	return ix
}

// resolve finds the column of each field. override wins over aliases; it may
// be a header text or a column letter.
func resolve(ix colIndex, fields map[string][]string, override map[string]string, prefix string) (map[string]int, map[string]string) {
	cols, matched := map[string]int{}, map[string]string{}
	for f, aliases := range fields {
		if o, ok := override[prefix+f]; ok {
			if o == "" {
				continue
			}
			if c, ok := ix[normHeader(o)]; ok {
				cols[f], matched[prefix+f] = c, o
				continue
			}
			if c, ok := letterCol(o); ok {
				cols[f], matched[prefix+f] = c, o
			}
			continue
		}
		for _, a := range aliases {
			if c, ok := ix[normHeader(a)]; ok {
				cols[f], matched[prefix+f] = c, a
				break
			}
		}
	}
	return cols, matched
}

func letterCol(s string) (int, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || len(s) > 3 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return 0, false
		}
		n = n*26 + int(c-'A'+1)
	}
	return n - 1, true
}

func pick(row []string, rowNo int, cols map[string]int) map[string]val {
	out := map[string]val{}
	for f, c := range cols {
		if v := cell(row, c); v != "" {
			out[f] = val{V: v, Ref: CellRef(c, rowNo)}
		}
	}
	return out
}

// headerScore counts how many of spec's headers appear in row.
func headerScore(row []string, s Spec) int {
	ix := indexHeaders(row)
	n := 0
	for _, fields := range []map[string][]string{s.Header, s.Line, s.Expense} {
		for _, aliases := range fields {
			for _, a := range aliases {
				if _, ok := ix[normHeader(a)]; ok {
					n++
					break
				}
			}
		}
	}
	return n
}

// findHeaderRow returns the 0-based index of the header row among the first
// rows of a sheet. Headers named in a manual mapping count too.
func findHeaderRow(rows [][]string, s Spec, override ...map[string]string) (int, int) {
	best, score := -1, 0
	for i := 0; i < len(rows) && i < 10; i++ {
		n := headerScore(rows[i], s)
		if len(override) > 0 {
			ix := indexHeaders(rows[i])
			for _, h := range override[0] {
				if _, ok := ix[normHeader(h)]; ok && h != "" {
					n++
				}
			}
		}
		if n > score {
			best, score = i, n
		}
	}
	return best, score
}

// hasRequired reports whether row has every header in req.
func hasRequired(rows [][]string, req []string) bool {
	if len(req) == 0 {
		return false
	}
	ix := colIndex{}
	for i := 0; i < len(rows) && i < 10; i++ {
		for k, v := range indexHeaders(rows[i]) {
			ix[k] = v
		}
	}
	for _, h := range req {
		if _, ok := ix[normHeader(h)]; !ok {
			return false
		}
	}
	return true
}

// Detect picks the spec for a sheet: a spec of the chosen preset (or of any
// preset when preset is "") whose identifying headers are all present, else
// the generic spec of the entity the sheet's headers (or name) suggest.
func Detect(preset string, sh Sheet) (Spec, bool) {
	for _, p := range Presets {
		if preset != "" && p.ID != preset {
			continue
		}
		for _, s := range p.Specs {
			if hasRequired(sh.Rows, s.Require) {
				s.Preset = p.ID
				return s, true
			}
		}
	}
	if preset == "" {
		preset = GenericPreset.ID
	}
	if preset == PresetA.ID {
		// Format A files carry explanation sheets; only the matched ones count.
		return Spec{}, false
	}
	// Best generic match by header overlap, the sheet name breaking ties.
	hint := entityHint(sh.Name)
	if hint == "" {
		hint = entityHint(sh.File)
	}
	var best Spec
	bestScore := 0
	ents := make([]string, 0, len(generic))
	for e := range generic {
		ents = append(ents, e)
	}
	sort.Strings(ents)
	for _, e := range ents {
		s := genericSpec(preset, e)
		_, n := findHeaderRow(sh.Rows, s)
		if e == hint {
			n++
		}
		if n > bestScore {
			best, bestScore = s, n
		}
	}
	if bestScore < 3 {
		return Spec{}, false
	}
	return best, true
}

// Parse reads the records of one sheet. It returns issues for rows it cannot
// place (e.g. an item row before any document header).
func Parse(sh Sheet, s Spec, a Assignment) ([]Record, []Issue, Assignment) {
	var recs []Record
	var issues []Issue
	issue := func(row int, ref, code, msg string) {
		issues = append(issues, Issue{Level: "error", File: sh.File, Sheet: sh.Name, Row: row, Cell: ref, Code: code, Message: msg})
	}
	layout := s.Layout
	if a.Layout != "" {
		layout = a.Layout
	}
	a.Matched = map[string]string{}
	newRec := func(rowNo int, f map[string]val) Record {
		return Record{Entity: s.Entity, File: sh.File, Sheet: sh.Name, Row: rowNo, FirstRef: CellRef(0, rowNo), F: f, Spec: &s}
	}

	if layout == LayoutRowType {
		n := len(s.RowTypes)
		if len(sh.Rows) < n {
			return nil, []Issue{{Level: "error", File: sh.File, Sheet: sh.Name, Code: "no_header", Message: "the column title rows are missing"}}, a
		}
		maps := map[string]map[string]int{}
		for i := 0; i < n; i++ {
			kind := strings.ToLower(cell(sh.Rows[i], 0))
			ix := indexHeaders(sh.Rows[i])
			var fields map[string][]string
			var prefix string
			switch {
			case len(s.RowTypes) > 0 && kind == s.RowTypes[0]:
				fields = s.Header
			case len(s.RowTypes) > 1 && kind == s.RowTypes[1]:
				fields, prefix = s.Line, "line."
			case len(s.RowTypes) > 2 && kind == s.RowTypes[2]:
				fields, prefix = s.Expense, "expense."
			default:
				continue
			}
			cols, m := resolve(ix, fields, a.Columns, prefix)
			maps[kind] = cols
			for k, v := range m {
				a.Matched[k] = v
			}
			if i == 0 {
				a.Headers = sh.Rows[i]
			}
		}
		var cur *Record
		for i := n; i < len(sh.Rows); i++ {
			row, rowNo := sh.Rows[i], i+1
			if blankRow(row) {
				continue
			}
			kind := strings.ToLower(cell(row, 0))
			cols, ok := maps[kind]
			if !ok {
				issue(rowNo, CellRef(0, rowNo), "unknown_row_type", fmt.Sprintf("column A must be one of %s", strings.ToUpper(strings.Join(s.RowTypes, ", "))))
				continue
			}
			switch kind {
			case s.RowTypes[0]:
				recs = append(recs, newRec(rowNo, pick(row, rowNo, cols)))
				cur = &recs[len(recs)-1]
			default:
				if cur == nil {
					issue(rowNo, CellRef(0, rowNo), "line_without_header", "this line comes before any HEADER row")
					continue
				}
				p := Part{Row: rowNo, F: pick(row, rowNo, cols)}
				if len(s.RowTypes) > 2 && kind == s.RowTypes[2] {
					cur.Expenses = append(cur.Expenses, p)
				} else {
					cur.Lines = append(cur.Lines, p)
				}
			}
		}
		return finish(recs, issues, a, s)
	}

	hr, _ := findHeaderRow(sh.Rows, s, a.Columns)
	if hr < 0 {
		return nil, []Issue{{Level: "error", File: sh.File, Sheet: sh.Name, Row: 1, Cell: "A1", Code: "no_header", Message: "no recognisable column titles in the first 10 rows"}}, a
	}
	a.Headers = sh.Rows[hr]
	ix := indexHeaders(sh.Rows[hr])
	hcols, m1 := resolve(ix, s.Header, a.Columns, "")
	lcols, m2 := resolve(ix, s.Line, a.Columns, "line.")
	ecols, m3 := resolve(ix, s.Expense, a.Columns, "expense.")
	for _, m := range []map[string]string{m1, m2, m3} {
		for k, v := range m {
			a.Matched[k] = v
		}
	}
	nonEmpty := func(f map[string]val) bool { return len(f) > 0 }
	byGroup := map[string]int{}
	var cur *Record
	for i := hr + 1; i < len(sh.Rows); i++ {
		row, rowNo := sh.Rows[i], i+1
		if blankRow(row) {
			continue
		}
		hf := pick(row, rowNo, hcols)
		lf := pick(row, rowNo, lcols)
		ef := pick(row, rowNo, ecols)
		switch layout {
		case LayoutFlat:
			recs = append(recs, newRec(rowNo, hf))
		case LayoutGrouped:
			key := strings.ToLower(hf[s.GroupBy].V)
			idx, seen := byGroup[key]
			if key == "" || !seen {
				recs = append(recs, newRec(rowNo, hf))
				idx = len(recs) - 1
				if key != "" {
					byGroup[key] = idx
				}
			}
			if nonEmpty(lf) {
				recs[idx].Lines = append(recs[idx].Lines, Part{Row: rowNo, F: lf})
			}
			if nonEmpty(ef) {
				recs[idx].Expenses = append(recs[idx].Expenses, Part{Row: rowNo, F: ef})
			}
			continue
		case LayoutContinuation:
			start := false
			for _, k := range s.ContinuationKeys {
				if _, ok := hf[k]; ok {
					start = true
				}
			}
			if start {
				recs = append(recs, newRec(rowNo, hf))
				cur = &recs[len(recs)-1]
			} else if cur == nil {
				issue(rowNo, CellRef(0, rowNo), "line_without_header", "this continuation row comes before any document")
				continue
			}
			if nonEmpty(lf) {
				cur.Lines = append(cur.Lines, Part{Row: rowNo, F: lf})
			}
			if nonEmpty(ef) {
				cur.Expenses = append(cur.Expenses, Part{Row: rowNo, F: ef})
			}
		}
	}
	return finish(recs, issues, a, s)
}

func finish(recs []Record, issues []Issue, a Assignment, s Spec) ([]Record, []Issue, Assignment) {
	a.Rows = len(recs)
	if a.DateOrder == "" {
		var dates []string
		for _, r := range recs {
			for f, v := range r.F {
				if f == "date" || strings.HasSuffix(f, "_date") {
					dates = append(dates, v.V)
				}
			}
		}
		a.DateOrder = dateOrder(dates, s.DateOrder)
	}
	return recs, issues, a
}
