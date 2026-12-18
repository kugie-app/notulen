package vat

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/banking/statement"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// FakturStatuses are the tax invoice statuses a sales invoice can carry.
var FakturStatuses = map[string]bool{"none": true, "draft": true, "uploaded": true, "approved": true, "replaced": true, "cancelled": true}

// ValidNSFP reports whether s looks like a tax invoice number: 13 to 20
// digits once separators are removed (Coretax numbers are 17 digits; older
// e-Faktur numbers 16).
func ValidNSFP(s string) bool {
	d := Digits(s)
	return len(d) >= 13 && len(d) <= 20
}

// FakturInput records the tax invoice Coretax issued for a sales invoice.
type FakturInput struct {
	NSFP   string     `json:"nsfp"`
	Date   datex.Date `json:"date"`
	Status string     `json:"status"` // default approved (or none when nsfp is empty)
}

// SetFaktur stores the tax invoice number, date and status on a posted
// sales invoice. It changes no amounts, so it is allowed in a reported VAT
// period and after the lock date.
func SetFaktur(ctx context.Context, q dbx.Querier, id uuid.UUID, in FakturInput) error {
	in.NSFP = strings.TrimSpace(in.NSFP)
	if in.Status == "" {
		in.Status = "approved"
		if in.NSFP == "" {
			in.Status = "none"
		}
	}
	f := map[string]string{}
	if in.NSFP != "" && !ValidNSFP(in.NSFP) {
		f["nsfp"] = "invalid_nsfp"
	}
	if !FakturStatuses[in.Status] {
		f["status"] = "invalid"
	}
	if in.NSFP == "" && in.Status != "none" && in.Status != "draft" {
		f["nsfp"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	var number string
	err := q.QueryRow(ctx, `UPDATE sales_invoices SET faktur_number = $3, faktur_date = COALESCE($4, faktur_date, date), faktur_status = $5, updated_at = now()
		WHERE business_id = $1 AND id = $2 AND state = 'posted' RETURNING number`,
		tenancy.From(ctx).ID, id, in.NSFP, in.Date.Ptr(), in.Status).Scan(&number)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "sales_invoice", EntityID: id,
		Summary: number + " faktur pajak " + in.NSFP + " (" + in.Status + ")"})
}

// columns finds the header row of a spreadsheet and the column of each key.
// keys maps a key to header keywords (lowercase). A keyword matching a whole
// header cell wins over one contained in it, and a column is used once.
// required keys must be found.
func columns(rows [][]string, keys map[string][]string, required ...string) (int, map[string]int, bool) {
	order := make([]string, 0, len(keys))
	for k := range keys {
		order = append(order, k)
	}
	sort.Strings(order)
	for i, row := range rows {
		if i > 20 {
			break
		}
		heads := make([]string, len(row))
		for j, c := range row {
			heads[j] = normHeader(c)
		}
		cols := map[string]int{}
		used := map[int]bool{}
		for _, exact := range []bool{true, false} {
			for _, k := range order {
				if _, ok := cols[k]; ok {
					continue
				}
			kw:
				for _, kw := range keys[k] {
					for j, h := range heads {
						if h == "" || used[j] {
							continue
						}
						if (exact && h == kw) || (!exact && strings.Contains(h, kw)) {
							cols[k], used[j] = j, true
							break kw
						}
					}
				}
			}
		}
		ok := true
		for _, k := range required {
			if _, found := cols[k]; !found {
				ok = false
			}
		}
		if ok {
			return i, cols, true
		}
	}
	return 0, nil, false
}

func normHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	space := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func cell(row []string, cols map[string]int, key string) string {
	i, ok := cols[key]
	if !ok || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(row[i]), "'"))
}

// coretaxStatus maps a status text from a Coretax list to ours.
func coretaxStatus(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "cancel") || strings.Contains(s, "batal"):
		return "cancelled"
	case strings.Contains(s, "amend") || strings.Contains(s, "replac") || strings.Contains(s, "pengganti") || strings.Contains(s, "diganti"):
		return "replaced"
	case strings.Contains(s, "upload"):
		return "uploaded"
	case strings.Contains(s, "draft") || strings.Contains(s, "created") || strings.Contains(s, "konsep"):
		return "draft"
	}
	return "approved"
}

// FakturImportRow is the outcome of one row of a faktur number import.
type FakturImportRow struct {
	Row       int        `json:"row"`
	Reference string     `json:"reference"`
	NSFP      string     `json:"nsfp"`
	Result    string     `json:"result"` // updated, not_found, invalid_nsfp
	InvoiceID *uuid.UUID `json:"invoice_id,omitempty"`
}

// FakturImportResult summarises a faktur number import.
type FakturImportResult struct {
	Updated  int               `json:"updated"`
	NotFound int               `json:"not_found"`
	Invalid  int               `json:"invalid"`
	Rows     []FakturImportRow `json:"rows"`
}

var fakturKeys = map[string][]string{
	"reference": {"referensi", "reference", "ref"},
	"nsfp":      {"nomor faktur", "no faktur", "nsfp", "tax invoice number", "nomor fp"},
	"date":      {"tanggal faktur", "tax invoice date", "tanggal", "date"},
	"status":    {"status"},
}

// ImportFakturNumbers reads Coretax's exported output tax invoice list (CSV
// or XLSX with a reference column holding the Notulen invoice number and the
// tax invoice number) and records the numbers on the matching invoices.
func ImportFakturNumbers(ctx context.Context, q dbx.Querier, fileName string, data []byte) (*FakturImportResult, error) {
	rows, xlsx, err := statement.Read(fileName, data)
	if err != nil {
		return nil, httpjson.BadRequest("bad_file", "could not read the file as CSV or XLSX")
	}
	head, cols, ok := columns(rows, fakturKeys, "reference", "nsfp")
	if !ok {
		return nil, httpjson.Invalid(map[string]string{"file": "columns_not_found"})
	}
	res := &FakturImportResult{Rows: []FakturImportRow{}}
	for i := head + 1; i < len(rows); i++ {
		ref, nsfp := cell(rows[i], cols, "reference"), cell(rows[i], cols, "nsfp")
		if ref == "" && nsfp == "" {
			continue
		}
		r := FakturImportRow{Row: i + 1, Reference: ref, NSFP: nsfp}
		if !ValidNSFP(nsfp) {
			r.Result = "invalid_nsfp"
			res.Invalid++
			res.Rows = append(res.Rows, r)
			continue
		}
		in := FakturInput{NSFP: nsfp, Status: "approved"}
		if s := cell(rows[i], cols, "status"); s != "" {
			in.Status = coretaxStatus(s)
		}
		if s := cell(rows[i], cols, "date"); s != "" {
			if t, err := statement.ParseDate(s, "", time.Now().Year(), xlsx); err == nil {
				in.Date = datex.Of(t)
			}
		}
		var id uuid.UUID
		err := q.QueryRow(ctx, `SELECT id FROM sales_invoices WHERE business_id = $1 AND number = $2 AND state = 'posted'`, tenancy.From(ctx).ID, ref).Scan(&id)
		if dbx.IsNoRows(err) {
			r.Result = "not_found"
			res.NotFound++
			res.Rows = append(res.Rows, r)
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := SetFaktur(ctx, q, id, in); err != nil {
			return nil, err
		}
		r.Result, r.InvoiceID = "updated", &id
		res.Updated++
		res.Rows = append(res.Rows, r)
	}
	return res, nil
}
