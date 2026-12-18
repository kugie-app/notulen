package export

import (
	"encoding/csv"
	"io"
)

// WriteCSV writes a UTF-8 CSV with a byte order mark (so Excel opens it as
// UTF-8), a header row, the rows and the totals. Numbers are plain
// ("1234567.50") so any spreadsheet can parse them.
func WriteCSV(w io.Writer, rep *Report) error {
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	head := make([]string, len(rep.Columns))
	for i, c := range rep.Columns {
		head[i] = c.Label
	}
	if err := cw.Write(head); err != nil {
		return err
	}
	for _, rows := range [][]Row{rep.Rows, rep.Totals} {
		for _, r := range rows {
			rec := make([]string, len(rep.Columns))
			for i, c := range rep.Columns {
				if i < len(r.Values) {
					rec[i] = plain(c, r.Values[i])
				}
			}
			if err := cw.Write(rec); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}
