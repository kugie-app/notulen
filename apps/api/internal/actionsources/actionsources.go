// Package actionsources registers the document-based sources of the
// "Perlu tindakan" action center: overdue receivables (sales invoices) and
// payables (purchase bills), replacing the ledger-based fallbacks of package
// actions under the same names; pending "Saya sudah bayar" payment claims;
// the VAT period still to report; and withholdings without a slip number.
//
// It lives apart from sales, purchases and vat so none of them import each
// other, and it imports package actions so its init runs after (and so
// replaces) the fallbacks.
package actionsources

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/actions"
	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

func init() {
	app.RegisterActionSource("receivables_overdue", ReceivablesOverdue)
	app.RegisterActionSource("payables_overdue", PayablesOverdue)
	app.RegisterActionSource("payment_claims", PaymentClaims)
	app.RegisterActionSource("vat_period_due", VATPeriodDue)
	app.RegisterActionSource("withholding_slips_missing", WithholdingSlipsMissing)
}

func rp(d money.D) string { return "Rp " + export.FormatAmount(d, 0, "id") }

func rpEn(d money.D) string { return "Rp " + export.FormatAmount(d, 0, "en") }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// overdue builds one action from per-contact overdue amounts.
func overdue(kind string, contacts map[uuid.UUID]bool, total money.D, oldest time.Time, today time.Time) []app.Action {
	if len(contacts) == 0 {
		return nil
	}
	a := app.Action{Key: kind, Kind: kind, Tone: "negative", Priority: 10, Count: len(contacts), Amount: &total, DueDate: &oldest,
		Detail:   "Total " + rp(total) + fmt.Sprintf(", tertua %d hari", int(today.Sub(oldest).Hours()/24)),
		DetailEn: "Total " + rpEn(total) + fmt.Sprintf(", oldest %d days", int(today.Sub(oldest).Hours()/24))}
	n := len(contacts)
	if kind == "receivables_overdue" {
		a.Title, a.Label, a.Path, a.Module = fmt.Sprintf("%d pelanggan lewat jatuh tempo", n), "Ingatkan", "/sales/invoices?status=overdue", tenancy.ModSales
		a.TitleEn, a.LabelEn = fmt.Sprintf("%d %s overdue", n, plural(n, "customer", "customers")), "Remind"
	} else {
		a.Title, a.Label, a.Path, a.Module = fmt.Sprintf("%d utang ke supplier lewat jatuh tempo", n), "Bayar", "/purchases/bills?overdue=true", tenancy.ModPurchases
		a.TitleEn, a.LabelEn = fmt.Sprintf("%d supplier %s overdue", n, plural(n, "bill", "bills")), "Pay"
	}
	return []app.Action{a}
}

// ReceivablesOverdue lists customers with posted invoices past due (sales.OpenInvoices).
func ReceivablesOverdue(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	today := actions.Today()
	inv, err := sales.OpenInvoices(ctx, q, today, nil)
	if err != nil {
		return nil, err
	}
	contacts := map[uuid.UUID]bool{}
	total := money.Zero
	var oldest time.Time
	for _, x := range inv {
		if x.DaysOverdue <= 0 {
			continue
		}
		contacts[x.ContactID] = true
		total = total.Add(x.Balance)
		if oldest.IsZero() || x.DueDate.Before(oldest) {
			oldest = x.DueDate.Time
		}
	}
	return overdue("receivables_overdue", contacts, total, oldest, today), nil
}

// PayablesOverdue lists suppliers with bills past due (purchases.APAgeing).
func PayablesOverdue(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	today := actions.Today()
	bills, err := purchases.APAgeing(ctx, q, today, nil)
	if err != nil {
		return nil, err
	}
	contacts := map[uuid.UUID]bool{}
	total := money.Zero
	var oldest time.Time
	for _, x := range bills {
		if x.DaysOverdue <= 0 || !x.Balance.IsPositive() {
			continue
		}
		contacts[x.SupplierID] = true
		total = total.Add(x.Balance)
		if oldest.IsZero() || x.DueDate.Before(oldest) {
			oldest = x.DueDate.Time
		}
	}
	return overdue("payables_overdue", contacts, total, oldest, today), nil
}

// PaymentClaims lists customers' "Saya sudah bayar" claims waiting for review.
func PaymentClaims(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	var n int
	var total money.D
	var oldest *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0), min(paid_date) FROM payment_claims
		WHERE business_id = $1 AND status = 'pending'`, tenancy.From(ctx).ID).Scan(&n, &total, &oldest); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	return []app.Action{{Key: "payment_claims", Kind: "payment_claims", Tone: "warning", Priority: 10, Count: n, Amount: &total, DueDate: oldest,
		Title: fmt.Sprintf("%d konfirmasi pembayaran dari pelanggan", n), Detail: "Total " + rp(total) + ", cek mutasi bank lalu terima",
		TitleEn:  fmt.Sprintf("%d payment %s from customers", n, plural(n, "confirmation", "confirmations")),
		DetailEn: "Total " + rpEn(total) + ", check the bank statement, then accept",
		Label:    "Periksa", LabelEn: "Review", Entity: "payment_claim", Path: "/sales/payment-claims", Module: tenancy.ModSales}}, nil
}

var idMonths = []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

// VATPeriodDue reminds a PKP business, after the 15th, to report last
// month's VAT when that month has VAT documents and is not reported yet.
func VATPeriodDue(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	today := actions.Today()
	if today.Day() <= 15 {
		return nil, nil
	}
	p := vat.Period{Start: vat.MonthOf(today).AddDate(0, -1, 0)}
	var pkp, reported, any bool
	if err := q.QueryRow(ctx, `SELECT b.is_pkp,
			EXISTS (SELECT 1 FROM vat_periods v WHERE v.business_id = b.id AND v.period = $2 AND v.status = 'reported'),
			EXISTS (SELECT 1 FROM sales_invoices WHERE business_id = b.id AND state = 'posted' AND date BETWEEN $2 AND $3 AND (ppn <> 0 OR ppnbm <> 0))
			OR EXISTS (SELECT 1 FROM purchase_bills WHERE business_id = b.id AND status <> 'void' AND date BETWEEN $2 AND $3 AND ppn <> 0)
			OR EXISTS (SELECT 1 FROM expenses WHERE business_id = b.id AND status <> 'void' AND date BETWEEN $2 AND $3 AND ppn <> 0)
		FROM businesses b WHERE b.id = $1`, b.ID, p.Start, p.End()).Scan(&pkp, &reported, &any); err != nil {
		return nil, err
	}
	if !pkp || reported || !any {
		return nil, nil
	}
	// SPT Masa PPN is due by the end of the following month.
	due := vat.MonthOf(today).AddDate(0, 1, -1)
	month := idMonths[p.Start.Month()] + " " + fmt.Sprint(p.Start.Year())
	return []app.Action{{Key: "vat_period_due:" + p.String(), Kind: "vat_period_due", Tone: "warning", Priority: 30, DueDate: &due,
		Title: "Laporkan PPN " + month, Detail: "Ekspor faktur ke Coretax, cocokkan pajak masukan, lalu tutup masa PPN",
		TitleEn: "Report VAT for " + p.Start.Format("January 2006"), DetailEn: "Export tax invoices to Coretax, check input VAT, then close the VAT period",
		Label: "Buka rekap PPN", LabelEn: "Open VAT summary", Entity: "vat_period", Path: "/tax/vat/" + p.String(), Module: tenancy.ModTax}}, nil
}

// WithholdingSlipsMissing counts PPh withheld on bills and expenses that
// have no withholding slip (bukti potong) number yet.
func WithholdingSlipsMissing(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	var n int
	var total money.D
	var oldest *time.Time
	if err := q.QueryRow(ctx, `
		SELECT count(*), COALESCE(sum(amount), 0), min(date) FROM (
			SELECT w.amount, w.date FROM purchase_withholdings w JOIN purchase_bills b ON b.id = w.bill_id
			WHERE w.business_id = $1 AND b.status <> 'void' AND w.slip_number = ''
			UNION ALL
			SELECT w.amount, e.date FROM expense_withholdings w JOIN expenses e ON e.id = w.expense_id
			WHERE w.business_id = $1 AND e.status <> 'void' AND w.slip_number = ''
		) x`, tenancy.From(ctx).ID).Scan(&n, &total, &oldest); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	return []app.Action{{Key: "withholding_slips_missing", Kind: "withholding_slips_missing", Tone: "neutral", Priority: 30, Count: n, Amount: &total, DueDate: oldest,
		Title: fmt.Sprintf("%d potongan PPh belum ada nomor bukti potong", n), Detail: "Total " + rp(total) + ", ekspor BPPU ke Coretax lalu catat nomornya",
		TitleEn:  fmt.Sprintf("%d PPh %s without a withholding slip number", n, plural(n, "withholding", "withholdings")),
		DetailEn: "Total " + rpEn(total) + ", export the slips to Coretax, then record their numbers",
		Label:    "Lengkapi", LabelEn: "Complete", Path: "/tax/pph?missing_slip=1", Module: tenancy.ModTax}}, nil
}
