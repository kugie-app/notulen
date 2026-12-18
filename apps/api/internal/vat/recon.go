package vat

import (
	"context"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/banking/statement"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// InputRow is one row of Coretax's input VAT (Pajak Masukan) list.
type InputRow struct {
	Row        int        `json:"row"`
	SellerTIN  string     `json:"seller_tin"`
	SellerName string     `json:"seller_name,omitempty"`
	NSFP       string     `json:"nsfp"`
	Date       datex.Date `json:"date"`
	DPP        money.D    `json:"dpp"`
	PPN        money.D    `json:"ppn"`
}

// ReconMatch pairs a Coretax row with a Notulen document.
type ReconMatch struct {
	InputRow
	By       string `json:"by"` // nsfp, seller_amount
	Document Doc    `json:"document"`
	// AmountMismatch is set when matched by number but the PPN differs by a rupiah or more.
	AmountMismatch bool `json:"amount_mismatch"`
}

// Reconciliation is the result of matching Coretax's input VAT list
// against the period's bills and expenses.
type Reconciliation struct {
	Period string `json:"period"`
	// Matched rows.
	Matched []ReconMatch `json:"matched"`
	// MissingInBooks: in Coretax, not recorded in Notulen.
	MissingInBooks []InputRow `json:"missing_in_books"`
	// MissingInCoretax: Notulen documents with creditable PPN that Coretax does not list (yet).
	MissingInCoretax []Doc `json:"missing_in_coretax"`
	Totals           struct {
		CoretaxPPN money.D `json:"coretax_ppn"`
		BooksPPN   money.D `json:"books_ppn"`
	} `json:"totals"`
}

var inputKeys = map[string][]string{
	"tin":  {"npwp penjual", "npwp pkp penjual", "seller tin", "npwp", "tin"},
	"name": {"nama penjual", "seller name", "nama"},
	"nsfp": {"nomor faktur", "no faktur", "nsfp", "tax invoice number", "nomor fp"},
	"date": {"tanggal faktur", "tax invoice date", "tanggal", "date"},
	"dpp":  {"dpp", "harga jual", "tax base", "selling price"},
	"ppn":  {"ppn", "vat"},
}

// ParseInputList reads the input VAT list file (CSV or XLSX).
func ParseInputList(fileName string, data []byte) ([]InputRow, error) {
	rows, xlsx, err := statement.Read(fileName, data)
	if err != nil {
		return nil, httpjson.BadRequest("bad_file", "could not read the file as CSV or XLSX")
	}
	head, cols, ok := columns(rows, inputKeys, "tin", "nsfp", "ppn")
	if !ok {
		return nil, httpjson.Invalid(map[string]string{"file": "columns_not_found"})
	}
	out := []InputRow{}
	for i := head + 1; i < len(rows); i++ {
		r := InputRow{Row: i + 1, SellerTIN: normTIN(cell(rows[i], cols, "tin")), SellerName: cell(rows[i], cols, "name"),
			NSFP: cell(rows[i], cols, "nsfp"), DPP: money.Zero, PPN: money.Zero}
		if r.SellerTIN == "" && r.NSFP == "" {
			continue
		}
		if s := cell(rows[i], cols, "date"); s != "" {
			if t, err := statement.ParseDate(s, "", time.Now().Year(), xlsx); err == nil {
				r.Date = datex.Of(t)
			}
		}
		if s := cell(rows[i], cols, "dpp"); s != "" {
			if d, err := statement.ParseAmount(s, 0, xlsx); err == nil {
				r.DPP = d
			}
		}
		if s := cell(rows[i], cols, "ppn"); s != "" {
			d, err := statement.ParseAmount(s, 0, xlsx)
			if err != nil {
				return nil, httpjson.Invalid(map[string]string{"file": "invalid_amount_row_" + itoa(i+1)})
			}
			r.PPN = d
		}
		out = append(out, r)
	}
	return out, nil
}

func itoa(i int) string { return strconv.Itoa(i) }

// Reconcile matches input against the period's bills and expenses with VAT:
// first by tax invoice number (bills of any date), then by seller NPWP and
// PPN amount (within one rupiah).
func Reconcile(ctx context.Context, q dbx.Querier, p Period, input []InputRow) (*Reconciliation, error) {
	b := tenancy.From(ctx)
	ws, err := Compute(ctx, q, p)
	if err != nil {
		return nil, err
	}
	var cands []Doc
	for _, d := range ws.InputDocs {
		if d.Type == "purchase_bill" || d.Type == "expense" {
			cands = append(cands, d)
		}
	}
	// Bills outside the period that carry a number from the list.
	var nums []string
	for _, r := range input {
		if n := Digits(r.NSFP); n != "" {
			nums = append(nums, n)
		}
	}
	if len(nums) > 0 {
		extra, err := scanDocs(ctx, q, "purchase_bill", `
			SELECT x.id, x.number, x.date, x.supplier_id, c.name, c.tax_id_number, x.tax_invoice_number, x.transaction_code,
			       x.dpp, x.other_dpp, x.ppn, x.ppnbm,
			       CASE WHEN x.ppn_creditable AND x.transaction_type NOT IN ('NON_CREDITABLE','DIGUNGGUNG') THEN x.ppn ELSE 0 END, x.transaction_type
			FROM purchase_bills x JOIN contacts c ON c.id = x.supplier_id
			WHERE x.business_id = $1 AND x.status <> 'void' AND NOT (x.date BETWEEN $2 AND $3)
			  AND regexp_replace(x.tax_invoice_number, '[^0-9]', '', 'g') = ANY($4)`, b.ID, p.Start, p.End(), nums)
		if err != nil {
			return nil, err
		}
		cands = append(cands, extra...)
	}

	res := &Reconciliation{Period: p.String(), Matched: []ReconMatch{}, MissingInBooks: []InputRow{}, MissingInCoretax: []Doc{}}
	res.Totals.CoretaxPPN, res.Totals.BooksPPN = money.Zero, money.Zero
	used := make([]bool, len(cands))
	matched := make([]bool, len(input))
	one := decimal.NewFromInt(1)
	for i, r := range input {
		res.Totals.CoretaxPPN = res.Totals.CoretaxPPN.Add(r.PPN)
		n := Digits(r.NSFP)
		if n == "" {
			continue
		}
		for j, d := range cands {
			if !used[j] && Digits(d.NSFP) == n {
				used[j], matched[i] = true, true
				res.Matched = append(res.Matched, ReconMatch{InputRow: r, By: "nsfp", Document: d,
					AmountMismatch: !d.PPN.Sub(r.PPN).Abs().LessThan(one)})
				break
			}
		}
	}
	for i, r := range input {
		if matched[i] || r.SellerTIN == "" {
			continue
		}
		for j, d := range cands {
			if !used[j] && normTIN(d.TaxID) == r.SellerTIN && d.PPN.Sub(r.PPN).Abs().LessThan(one) {
				used[j], matched[i] = true, true
				res.Matched = append(res.Matched, ReconMatch{InputRow: r, By: "seller_amount", Document: d})
				break
			}
		}
	}
	for i, r := range input {
		if !matched[i] {
			res.MissingInBooks = append(res.MissingInBooks, r)
		}
	}
	for j, d := range cands {
		inPeriod := !d.Date.Before(p.Start) && !d.Date.After(p.End())
		if inPeriod {
			res.Totals.BooksPPN = res.Totals.BooksPPN.Add(d.CreditablePPN)
		}
		if !used[j] && inPeriod && d.CreditablePPN.IsPositive() {
			res.MissingInCoretax = append(res.MissingInCoretax, d)
		}
	}
	return res, nil
}
