package purchases

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MCP tools for purchases (PRO-2006). Amounts are IDR decimal strings,
// dates YYYY-MM-DD.

func init() {
	read := func(name, desc string) app.MCPTool {
		return app.MCPTool{Name: name, Description: desc, Module: tenancy.ModPurchases, Action: tenancy.View}
	}
	app.RegisterMCPTool(app.MCPToolOf(read("list_bills",
		"List supplier bills (purchase invoices), newest first. Filter by date range, supplier, status (open, partial, paid, void), unpaid only, or text (number, supplier, supplier invoice number)."), mcpListBills))
	app.RegisterMCPTool(app.MCPToolOf(read("get_bill",
		"Get one supplier bill by id or number (e.g. BILL/2026/12/0001) with lines, taxes (DPP, PPN), PPh withheld, amount paid and balance."), mcpGetBill))
	app.RegisterMCPTool(app.MCPToolOf(read("ap_ageing",
		"Accounts payable ageing as of a date: each open supplier bill with its balance and days overdue, and totals per bucket (current, 1-30, 31-60, 61-90, over 90 days)."), mcpAPAgeing))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_bill", Module: tenancy.ModPurchases, Action: tenancy.Create, Write: true,
		Description: "Record a supplier bill and post it to the books. Lines are either an item (item_id, qty, unit_price) or an account (account_id or account_code, unit_price) with optional tax codes such as PPN12 or PPH23-KONSULTAN. Needs Notulen Pro."}, mcpCreateBill))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "record_bill_payment", Module: tenancy.ModPurchases, Action: tenancy.Create, Write: true,
		Description: "Pay one supplier bill (fully by default, or a given amount) from a cash or bank account (account_id or account_code). Needs Notulen Pro."}, mcpRecordPayment))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_bill", Module: tenancy.ModPurchases, Action: tenancy.Delete, Write: true,
		Description: "Void a supplier bill by id or number: reverses its journal, stock and PPh withheld. Refused (bill_has_payments) while payments, " +
			"down payment applications or returns exist on it; void those first. Refused in a locked period. Needs Notulen Pro."}, mcpVoidBill))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_bill_payment", Module: tenancy.ModPurchases, Action: tenancy.Delete, Write: true,
		Description: "Void a supplier bill payment by id or number: reverses its journal (and any giro clearing) and reopens the bills it paid. " +
			"Refused when its overpayment credit was already applied, and in a locked period. Needs Notulen Pro."}, mcpVoidPayment))
}

func mcpDate(field, v string, def time.Time) (time.Time, error) {
	if strings.TrimSpace(v) == "" {
		return def, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, httpjson.Invalid(map[string]string{field: "invalid_date"})
	}
	return t, nil
}

func mcpAmount(field, v string) (money.D, error) {
	if strings.TrimSpace(v) == "" {
		return money.Zero, nil
	}
	d, err := money.Parse(strings.TrimSpace(v))
	if err != nil {
		return d, httpjson.Invalid(map[string]string{field: "invalid_amount"})
	}
	return d, nil
}

type mcpListBillsIn struct {
	From       string `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD"`
	To         string `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD"`
	SupplierID string `json:"supplier_id,omitempty" jsonschema:"Supplier contact id"`
	Status     string `json:"status,omitempty" jsonschema:"open, partial, paid or void"`
	Unpaid     bool   `json:"unpaid,omitempty" jsonschema:"Only bills with a balance"`
	Query      string `json:"query,omitempty" jsonschema:"Text in the number, supplier name or supplier invoice number"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum rows (default 100)"`
}

func mcpListBills(ctx context.Context, d *app.Deps, in mcpListBillsIn) (map[string]any, error) {
	var f ListFilter
	var err error
	if f.From, err = mcpDate("from", in.From, time.Time{}); err != nil {
		return nil, err
	}
	if f.To, err = mcpDate("to", in.To, time.Time{}); err != nil {
		return nil, err
	}
	if in.SupplierID != "" {
		id, err := uuid.Parse(in.SupplierID)
		if err != nil {
			return nil, httpjson.Invalid(map[string]string{"supplier_id": "invalid"})
		}
		f.SupplierID = &id
	}
	f.Status, f.Unpaid, f.Query, f.Limit = in.Status, in.Unpaid, in.Query, in.Limit
	if f.Limit <= 0 {
		f.Limit = 100
	}
	rows, err := List(ctx, d.Pool, "purchase_bills", f)
	if err != nil {
		return nil, err
	}
	return map[string]any{"bills": rows, "count": len(rows)}, nil
}

type mcpGetBillIn struct {
	ID     string `json:"id,omitempty" jsonschema:"Bill id"`
	Number string `json:"number,omitempty" jsonschema:"Bill number, e.g. BILL/2026/12/0001"`
}

func billIDByNumber(ctx context.Context, q dbx.Querier, id, number string) (uuid.UUID, error) {
	if id != "" {
		u, err := uuid.Parse(id)
		if err != nil {
			return u, httpjson.Invalid(map[string]string{"id": "invalid"})
		}
		return u, nil
	}
	var u uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM purchase_bills WHERE business_id = $1 AND number = $2`, tenancy.From(ctx).ID, strings.TrimSpace(number)).Scan(&u)
	if dbx.IsNoRows(err) {
		return u, httpjson.ErrNotFound
	}
	return u, err
}

func mcpGetBill(ctx context.Context, d *app.Deps, in mcpGetBillIn) (Bill, error) {
	id, err := billIDByNumber(ctx, d.Pool, in.ID, in.Number)
	if err != nil {
		return Bill{}, err
	}
	return GetBill(ctx, d.Pool, id)
}

type mcpAgeingIn struct {
	AsOf       string `json:"as_of,omitempty" jsonschema:"Date YYYY-MM-DD; default today"`
	SupplierID string `json:"supplier_id,omitempty" jsonschema:"Only this supplier"`
}

func mcpAPAgeing(ctx context.Context, d *app.Deps, in mcpAgeingIn) (map[string]any, error) {
	asOf, err := mcpDate("as_of", in.AsOf, today())
	if err != nil {
		return nil, err
	}
	var sup *uuid.UUID
	if in.SupplierID != "" {
		id, err := uuid.Parse(in.SupplierID)
		if err != nil {
			return nil, httpjson.Invalid(map[string]string{"supplier_id": "invalid"})
		}
		sup = &id
	}
	bills, err := APAgeing(ctx, d.Pool, asOf, sup)
	if err != nil {
		return nil, err
	}
	totals := map[string]money.D{}
	total := money.Zero
	for _, b := range bills {
		k := AgeingBuckets[b.Bucket].En
		totals[k] = totals[k].Add(b.Balance)
		total = total.Add(b.Balance)
	}
	return map[string]any{"as_of": asOf.Format("2006-01-02"), "bills": bills, "bucket_totals": totals, "total": total}, nil
}

type mcpBillLineIn struct {
	ItemID      string   `json:"item_id,omitempty" jsonschema:"Item id (for a product or service line)"`
	AccountID   string   `json:"account_id,omitempty" jsonschema:"Expense or other account id (for a line without an item)"`
	AccountCode string   `json:"account_code,omitempty" jsonschema:"Account code instead of account_id, e.g. 6-1002"`
	Description string   `json:"description,omitempty"`
	Qty         string   `json:"qty,omitempty" jsonschema:"Quantity, default 1"`
	UnitPrice   string   `json:"unit_price" jsonschema:"Unit price in IDR"`
	TaxCodes    []string `json:"tax_codes,omitempty" jsonschema:"Tax codes from the tax master, e.g. PPN12, PPH23-KONSULTAN"`
}

type mcpCreateBillIn struct {
	SupplierID            string          `json:"supplier_id" jsonschema:"Supplier contact id"`
	Date                  string          `json:"date" jsonschema:"Bill date YYYY-MM-DD"`
	DueDate               string          `json:"due_date,omitempty" jsonschema:"Due date YYYY-MM-DD; default from the supplier's payment terms"`
	SupplierInvoiceNumber string          `json:"supplier_invoice_number,omitempty"`
	TaxInvoiceNumber      string          `json:"tax_invoice_number,omitempty" jsonschema:"Supplier's tax invoice (faktur pajak) number"`
	TaxInvoiceDate        string          `json:"tax_invoice_date,omitempty" jsonschema:"Tax invoice date YYYY-MM-DD"`
	PricesIncludeTax      *bool           `json:"prices_include_tax,omitempty"`
	PPNCreditable         *bool           `json:"ppn_creditable,omitempty" jsonschema:"false when the input VAT can't be credited (it becomes part of the cost)"`
	Memo                  string          `json:"memo,omitempty"`
	Lines                 []mcpBillLineIn `json:"lines"`
}

func mcpCreateBill(ctx context.Context, d *app.Deps, in mcpCreateBillIn) (Bill, error) {
	sup, err := uuid.Parse(in.SupplierID)
	if err != nil {
		return Bill{}, httpjson.Invalid(map[string]string{"supplier_id": "invalid"})
	}
	date, err := mcpDate("date", in.Date, time.Time{})
	if err != nil {
		return Bill{}, err
	}
	due, err := mcpDate("due_date", in.DueDate, time.Time{})
	if err != nil {
		return Bill{}, err
	}
	taxDate, err := mcpDate("tax_invoice_date", in.TaxInvoiceDate, time.Time{})
	if err != nil {
		return Bill{}, err
	}
	bill := Bill{SupplierID: sup, Date: datex.Of(date), SupplierInvoiceNumber: in.SupplierInvoiceNumber, TaxInvoiceNumber: in.TaxInvoiceNumber,
		PricesIncludeTax: in.PricesIncludeTax, PPNCreditable: in.PPNCreditable, Memo: in.Memo}
	if !due.IsZero() {
		bill.DueDate = datex.Of(due)
	}
	if !taxDate.IsZero() {
		bill.TaxInvoiceDate = datex.Of(taxDate)
	}
	if date.IsZero() {
		bill.Date = datex.Date{}
	}
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		b := tenancy.From(ctx)
		for i, l := range in.Lines {
			qty, err := mcpAmount(lineField(i, "qty"), l.Qty)
			if err != nil {
				return err
			}
			if qty.IsZero() {
				qty = money.MustParse("1")
			}
			price, err := mcpAmount(lineField(i, "unit_price"), l.UnitPrice)
			if err != nil {
				return err
			}
			bl := BillLine{Description: l.Description, Qty: qty, UnitPrice: price}
			if l.ItemID != "" {
				id, err := uuid.Parse(l.ItemID)
				if err != nil {
					return httpjson.Invalid(map[string]string{lineField(i, "item_id"): "invalid"})
				}
				bl.ItemID, bl.LineType = &id, LineItem
			}
			if l.AccountID != "" || l.AccountCode != "" {
				var id uuid.UUID
				if l.AccountID != "" {
					if id, err = uuid.Parse(l.AccountID); err != nil {
						return httpjson.Invalid(map[string]string{lineField(i, "account_id"): "invalid"})
					}
				} else if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE business_id = $1 AND code = $2`, b.ID, l.AccountCode).Scan(&id); err != nil {
					return httpjson.Invalid(map[string]string{lineField(i, "account_code"): "not_found"})
				}
				bl.AccountID = &id
				if bl.ItemID == nil {
					bl.LineType = LineAccount
				}
			}
			if l.TaxCodes != nil {
				bl.TaxIDs = []uuid.UUID{}
				for _, c := range l.TaxCodes {
					var id uuid.UUID
					if err := tx.QueryRow(ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2`, b.ID, strings.TrimSpace(c)).Scan(&id); err != nil {
						return httpjson.Invalid(map[string]string{lineField(i, "tax_codes"): "tax_not_found"})
					}
					bl.TaxIDs = append(bl.TaxIDs, id)
				}
			}
			bill.Lines = append(bill.Lines, bl)
		}
		return SaveBill(ctx, tx, &bill)
	})
	if err != nil {
		return Bill{}, err
	}
	return GetBill(ctx, d.Pool, bill.ID)
}

type mcpPaymentIn struct {
	BillID      string `json:"bill_id,omitempty" jsonschema:"Bill id"`
	BillNumber  string `json:"bill_number,omitempty" jsonschema:"Bill number instead of bill_id"`
	Date        string `json:"date" jsonschema:"Payment date YYYY-MM-DD"`
	AccountID   string `json:"account_id,omitempty" jsonschema:"Cash or bank account id to pay from"`
	AccountCode string `json:"account_code,omitempty" jsonschema:"Cash or bank account code instead of account_id, e.g. 1-1101"`
	Amount      string `json:"amount,omitempty" jsonschema:"Cash to pay; default the bill's balance less any PPh withheld"`
	Method      string `json:"method,omitempty" jsonschema:"cash, bank_transfer (default), giro, cheque, credit_card or other"`
	GiroNumber  string `json:"giro_number,omitempty" jsonschema:"Required for giro and cheque"`
	Reference   string `json:"reference,omitempty"`
	PPhTaxCode  string `json:"pph_tax_code,omitempty" jsonschema:"PPh to withhold with this payment, a tax code such as PPH23-KONSULTAN. Only when the bill itself doesn't withhold it"`
	PPhBase     string `json:"pph_base,omitempty" jsonschema:"Amount the PPh is calculated on; default the bill's DPP not withheld on yet (required for an opening bill)"`
}

func mcpRecordPayment(ctx context.Context, d *app.Deps, in mcpPaymentIn) (Payment, error) {
	date, err := mcpDate("date", in.Date, time.Time{})
	if err != nil {
		return Payment{}, err
	}
	amount, err := mcpAmount("amount", in.Amount)
	if err != nil {
		return Payment{}, err
	}
	var p Payment
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		b := tenancy.From(ctx)
		billID, err := billIDByNumber(ctx, tx, in.BillID, in.BillNumber)
		if err != nil {
			return err
		}
		var sup uuid.UUID
		var balance money.D
		if err := tx.QueryRow(ctx, `SELECT supplier_id, balance FROM purchase_bills WHERE business_id = $1 AND id = $2`, b.ID, billID).Scan(&sup, &balance); err != nil {
			return httpjson.ErrNotFound
		}
		withholdings, withheld := []Withholding{}, money.Zero
		if code := strings.TrimSpace(in.PPhTaxCode); code != "" {
			var w Withholding
			if err := tx.QueryRow(ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2`, b.ID, code).Scan(&w.TaxID); err != nil {
				return httpjson.Invalid(map[string]string{"pph_tax_code": "tax_not_found"})
			}
			if w.Base, err = mcpAmount("pph_base", in.PPhBase); err != nil {
				return err
			}
			if _, err := resolvePaymentWithholding(ctx, tx, billID, uuid.Nil, date, "pph_", &w); err != nil {
				return err
			}
			withholdings, withheld = append(withholdings, w), w.Amount
		}
		balance = balance.Sub(withheld)
		if amount.IsZero() {
			amount = balance
		}
		var acct uuid.UUID
		if in.AccountID != "" {
			if acct, err = uuid.Parse(in.AccountID); err != nil {
				return httpjson.Invalid(map[string]string{"account_id": "invalid"})
			}
		} else if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE business_id = $1 AND code = $2`, b.ID, in.AccountCode).Scan(&acct); err != nil {
			return httpjson.Invalid(map[string]string{"account_code": "not_found"})
		}
		alloc := amount
		if alloc.GreaterThan(balance) {
			alloc = balance
		}
		p = Payment{Date: datex.Of(date), SupplierID: sup, AccountID: acct, Method: in.Method, GiroNumber: in.GiroNumber, Amount: amount,
			Reference: in.Reference, Allocations: []Allocation{{BillID: billID, Amount: alloc, Withholdings: withholdings}}}
		if date.IsZero() {
			p.Date = datex.Date{}
		}
		return SavePayment(ctx, tx, &p)
	})
	if err != nil {
		return Payment{}, err
	}
	return GetPayment(ctx, d.Pool, p.ID)
}

type mcpDocRef struct {
	ID     string `json:"id,omitempty" jsonschema:"Document id"`
	Number string `json:"number,omitempty" jsonschema:"Document number, if id is not known"`
}

// paymentIDByNumber resolves a supplier payment by id or number.
func paymentIDByNumber(ctx context.Context, q dbx.Querier, id, number string) (uuid.UUID, error) {
	if strings.TrimSpace(id) != "" {
		u, err := uuid.Parse(strings.TrimSpace(id))
		if err != nil {
			return u, httpjson.Invalid(map[string]string{"id": "invalid"})
		}
		return u, nil
	}
	if strings.TrimSpace(number) == "" {
		return uuid.Nil, httpjson.Invalid(map[string]string{"id": "required"})
	}
	var u uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM purchase_payments WHERE business_id = $1 AND number = $2`, tenancy.From(ctx).ID, strings.TrimSpace(number)).Scan(&u)
	if dbx.IsNoRows(err) {
		return u, httpjson.ErrNotFound
	}
	return u, err
}

// The void tools run the same service functions as the HTTP void handlers
// (h.void: one transaction around VoidBill / VoidPayment, which own the
// lock-date check, the void rules and the audit entry).

func mcpVoidBill(ctx context.Context, d *app.Deps, in mcpDocRef) (Bill, error) {
	if strings.TrimSpace(in.ID) == "" && strings.TrimSpace(in.Number) == "" {
		return Bill{}, httpjson.Invalid(map[string]string{"id": "required"})
	}
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if id, err = billIDByNumber(ctx, tx, strings.TrimSpace(in.ID), in.Number); err != nil {
			return err
		}
		return VoidBill(ctx, tx, id)
	})
	if err != nil {
		return Bill{}, err
	}
	return GetBill(ctx, d.Pool, id)
}

func mcpVoidPayment(ctx context.Context, d *app.Deps, in mcpDocRef) (Payment, error) {
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if id, err = paymentIDByNumber(ctx, tx, in.ID, in.Number); err != nil {
			return err
		}
		return VoidPayment(ctx, tx, id)
	})
	if err != nil {
		return Payment{}, err
	}
	return GetPayment(ctx, d.Pool, id)
}
