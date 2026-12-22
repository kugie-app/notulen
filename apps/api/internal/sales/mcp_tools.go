package sales

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MCP tools for sales (PRO-2006). Amounts are decimal strings, dates YYYY-MM-DD.

func init() {
	read := func(name, desc string) app.MCPTool {
		return app.MCPTool{Name: name, Description: desc, Module: tenancy.ModSales, Action: tenancy.View}
	}
	app.RegisterMCPTool(app.MCPToolOf(read("list_invoices",
		"List sales invoices, newest first. Filter by status (draft, unpaid, partial, overdue, awaiting_bank, paid, void), customer, date range or text."), mcpListInvoices))
	app.RegisterMCPTool(app.MCPToolOf(read("get_invoice",
		"Get one sales invoice with lines, tax amounts (DPP, DPP nilai lain, PPN), paid amount and balance, by id or number (e.g. INV/2026/12/0001)."), mcpGetInvoice))
	app.RegisterMCPTool(app.MCPToolOf(read("ar_ageing",
		"Accounts receivable ageing as of a date: open balance per customer in buckets current, 1-30, 31-60, 61-90 and over 90 days past due."), mcpAgeing))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_invoice", Module: tenancy.ModSales, Action: tenancy.Create, Write: true,
		Description: "Create and post a sales invoice. Lines take an item (id or code) or a description, qty, unit_price, optional tax codes (e.g. PPN12) and optionally the account to credit (account_id or account_code; default the item's income account). " +
			"number keeps a number from the previous system. For an opening receivable, prefer set_opening_balances with contact_id; or credit the opening balance equity account here with no tax. " +
			"Transaction code, tax-inclusive prices and payment terms default from the customer; code 04 applies DPP nilai lain 11/12 automatically. Needs Notulen Pro."}, mcpCreateInvoice))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "record_payment", Module: tenancy.ModSales, Action: tenancy.Create, Write: true,
		Description: "Record a customer payment against one invoice, optionally with PPh withheld by the customer (kind PPH23, PPH4_2 or PPH22) and bank charges. " +
			"amount is the receivable settled; the cash received is amount minus withholding minus bank charges. Needs Notulen Pro."}, mcpRecordPayment))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_invoice", Module: tenancy.ModSales, Action: tenancy.Delete, Write: true,
		Description: "Void a sales invoice by id or number: reverses its journal and stock. Refused (has_payments) while payments, applied down payments " +
			"or returns exist on it; void those first. Refused in a locked period. Needs Notulen Pro."}, mcpVoidInvoice))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_payment", Module: tenancy.ModSales, Action: tenancy.Delete, Write: true,
		Description: "Void a customer payment by id or number: reverses its journal and reopens the invoices it paid. Refused when its overpayment " +
			"credit was already applied to an invoice, and in a locked period. Needs Notulen Pro."}, mcpVoidPayment))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_customer_deposit", Module: tenancy.ModSales, Action: tenancy.Create, Write: true,
		Description: "Record a customer down payment (uang muka penjualan): money received from a customer before invoicing, or client funds held. " +
			"Debits the cash/bank account and credits the customer down payment liability (mapping sales_deposit) for that customer. " +
			"Apply it to the customer's invoices later with apply_customer_deposit. All customers share that one liability account; the split per customer lives on the deposits. " +
			"It needs money arriving in a bank account on a date: for funds already held at the opening date, use set_opening_balances on the liability account instead. Needs Notulen Pro."}, mcpCreateDeposit))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "apply_customer_deposit", Module: tenancy.ModSales, Action: tenancy.Create, Write: true,
		Description: "Apply a customer down payment (deposit) to a posted invoice of the same customer: debits the customer down payment liability " +
			"and credits accounts receivable, reducing the invoice balance. amount defaults to the smaller of the invoice balance and the deposit's unused balance. Needs Notulen Pro."}, mcpApplyDeposit))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_customer_deposit", Module: tenancy.ModSales, Action: tenancy.Delete, Write: true,
		Description: "Void a customer down payment by id or number: reverses its journal (cash/bank and the customer down payment liability). " +
			"Refused while it is applied to invoices, and for credits created by a payment or return (void that document instead). Needs Notulen Pro."}, mcpVoidDeposit))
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

type mcpListIn struct {
	Status     string `json:"status,omitempty" jsonschema:"draft, unpaid, partial, overdue, awaiting_bank, paid or void"`
	CustomerID string `json:"customer_id,omitempty" jsonschema:"Contact id of the customer"`
	From       string `json:"from,omitempty" jsonschema:"Invoice date from, YYYY-MM-DD"`
	To         string `json:"to,omitempty" jsonschema:"Invoice date to, YYYY-MM-DD"`
	Search     string `json:"search,omitempty" jsonschema:"Text in the number, customer name or reference"`
	Limit      int    `json:"limit,omitempty" jsonschema:"1 to 200, default 50"`
}

func mcpListInvoices(ctx context.Context, d *app.Deps, in mcpListIn) (map[string]any, error) {
	p := listParams{status: in.Status, search: strings.TrimSpace(in.Search), limit: 50}
	if in.Limit > 0 && in.Limit <= 200 {
		p.limit = in.Limit
	}
	if in.CustomerID != "" {
		id, err := uuid.Parse(in.CustomerID)
		if err != nil {
			return nil, httpjson.Invalid(map[string]string{"customer_id": "invalid"})
		}
		p.contactID = &id
	}
	for _, x := range []struct {
		f, v string
		dst  **time.Time
	}{{"from", in.From, &p.from}, {"to", in.To, &p.to}} {
		if x.v != "" {
			t, err := mcpDate(x.f, x.v, time.Time{})
			if err != nil {
				return nil, err
			}
			*x.dst = &t
		}
	}
	rows, err := ListInvoices(ctx, d.Pool, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"invoices": rows}, nil
}

type mcpGetIn struct {
	ID     string `json:"id,omitempty" jsonschema:"Invoice id"`
	Number string `json:"number,omitempty" jsonschema:"Invoice number, if id is not known"`
}

func mcpGetInvoice(ctx context.Context, d *app.Deps, in mcpGetIn) (*Invoice, error) {
	id, err := uuid.Parse(strings.TrimSpace(in.ID))
	if err != nil {
		if strings.TrimSpace(in.Number) == "" {
			return nil, httpjson.Invalid(map[string]string{"id": "required"})
		}
		if err := d.Pool.QueryRow(ctx, `SELECT id FROM sales_invoices WHERE business_id = $1 AND number = $2`, tenancy.From(ctx).ID, strings.TrimSpace(in.Number)).Scan(&id); err != nil {
			return nil, httpjson.ErrNotFound
		}
	}
	inv, err := GetInvoice(ctx, d.Pool, id)
	if err != nil {
		return nil, err
	}
	inv.PublicURL = publicURL(d.Cfg, inv.shareToken)
	return inv, nil
}

type mcpAgeingIn struct {
	AsOf string `json:"as_of,omitempty" jsonschema:"Date YYYY-MM-DD; default today"`
}

func mcpAgeing(ctx context.Context, d *app.Deps, in mcpAgeingIn) (map[string]any, error) {
	asOf, err := mcpDate("as_of", in.AsOf, today())
	if err != nil {
		return nil, err
	}
	rows, total, err := ARAgeing(ctx, d.Pool, asOf)
	if err != nil {
		return nil, err
	}
	return map[string]any{"as_of": asOf.Format("2006-01-02"), "buckets": AgeingBuckets, "customers": rows, "total": total}, nil
}

type mcpLineIn struct {
	ItemID      string   `json:"item_id,omitempty" jsonschema:"Item id"`
	ItemCode    string   `json:"item_code,omitempty" jsonschema:"Item code, if id is not known"`
	Description string   `json:"description,omitempty" jsonschema:"Line text; required without an item"`
	Qty         string   `json:"qty" jsonschema:"Quantity, decimal string"`
	UnitPrice   string   `json:"unit_price" jsonschema:"Price per unit in IDR, decimal string"`
	Discount    string   `json:"discount_percent,omitempty" jsonschema:"Line discount percent"`
	TaxCodes    []string `json:"tax_codes,omitempty" jsonschema:"Tax codes from the tax master, e.g. PPN12; omit to use the item's default tax"`
	AccountID   string   `json:"account_id,omitempty" jsonschema:"Account to credit instead of the item's income account (e.g. opening balance equity for an opening invoice)"`
	AccountCode string   `json:"account_code,omitempty" jsonschema:"Account code instead of account_id, e.g. 4-1000"`
}

type mcpCreateIn struct {
	CustomerID       string      `json:"customer_id" jsonschema:"Contact id of the customer"`
	Number           string      `json:"number,omitempty" jsonschema:"Invoice number to keep (e.g. from the previous system); must be unused. Default: the next Notulen number"`
	Date             string      `json:"date,omitempty" jsonschema:"Invoice date YYYY-MM-DD; default today"`
	DueDate          string      `json:"due_date,omitempty" jsonschema:"Due date; default from the customer's payment terms"`
	TransactionCode  string      `json:"transaction_code,omitempty" jsonschema:"Coretax code 01-10; default from the customer"`
	PricesIncludeTax *bool       `json:"prices_include_tax,omitempty"`
	Reference        string      `json:"reference,omitempty"`
	Notes            string      `json:"notes,omitempty"`
	Draft            bool        `json:"draft,omitempty" jsonschema:"Save as draft without posting"`
	Lines            []mcpLineIn `json:"lines"`
}

func parseAmount(field, v string) (money.D, error) {
	if strings.TrimSpace(v) == "" {
		return money.Zero, nil
	}
	d, err := money.Parse(strings.TrimSpace(v))
	if err != nil {
		return d, httpjson.Invalid(map[string]string{field: "invalid_amount"})
	}
	return d, nil
}

func mcpCreateInvoice(ctx context.Context, d *app.Deps, in mcpCreateIn) (*Invoice, error) {
	cid, err := uuid.Parse(in.CustomerID)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"customer_id": "required"})
	}
	date, err := mcpDate("date", in.Date, today())
	if err != nil {
		return nil, err
	}
	due, err := mcpDate("due_date", in.DueDate, time.Time{})
	if err != nil {
		return nil, err
	}
	b := tenancy.From(ctx)
	inv := &Invoice{Doc: Doc{Date: datex.Of(date), ContactID: cid, TransactionCode: in.TransactionCode, PricesIncludeTax: in.PricesIncludeTax,
		Reference: in.Reference, Notes: in.Notes, Number: in.Number}, DueDate: datex.Date{Time: due}, Draft: in.Draft}
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		for i, l := range in.Lines {
			var line Line
			if line.Qty, err = parseAmount(lineField(i, "qty"), l.Qty); err != nil {
				return err
			}
			if line.UnitPrice, err = parseAmount(lineField(i, "unit_price"), l.UnitPrice); err != nil {
				return err
			}
			if line.Discount.Percent, err = parseAmount(lineField(i, "discount_percent"), l.Discount); err != nil {
				return err
			}
			line.Description = l.Description
			if l.ItemID != "" || l.ItemCode != "" {
				var id uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT id FROM items WHERE business_id = $1 AND (id::text = $2 OR ($2 = '' AND code = $3))`,
					b.ID, l.ItemID, l.ItemCode).Scan(&id); err != nil {
					f := "item_code"
					if l.ItemID != "" {
						f = "item_id"
					}
					return httpjson.Invalid(map[string]string{lineField(i, f): "not_found"})
				}
				line.ItemID = &id
			}
			if l.AccountID != "" || l.AccountCode != "" {
				var id uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE business_id = $1 AND NOT is_archived AND (id::text = $2 OR ($2 = '' AND code = $3))`,
					b.ID, l.AccountID, l.AccountCode).Scan(&id); err != nil {
					f := "account_code"
					if l.AccountID != "" {
						f = "account_id"
					}
					return httpjson.Invalid(map[string]string{lineField(i, f): "not_found"})
				}
				line.AccountID = &id
			}
			if l.TaxCodes != nil {
				line.TaxIDs = []uuid.UUID{}
				for _, code := range l.TaxCodes {
					var id uuid.UUID
					if err := tx.QueryRow(ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2`, b.ID, code).Scan(&id); err != nil {
						return httpjson.Invalid(map[string]string{lineField(i, "tax_codes"): "not_found"})
					}
					line.TaxIDs = append(line.TaxIDs, id)
				}
			}
			inv.Lines = append(inv.Lines, line)
		}
		if err := SaveInvoice(ctx, tx, inv); err != nil {
			return err
		}
		return ensureToken(ctx, tx, inv.ID)
	})
	if err != nil {
		return nil, err
	}
	return mcpGetInvoice(ctx, d, mcpGetIn{ID: inv.ID.String()})
}

type mcpWithholdingIn struct {
	Kind       string `json:"kind" jsonschema:"PPH23, PPH4_2 or PPH22"`
	Amount     string `json:"amount,omitempty" jsonschema:"Amount withheld; default base x rate"`
	Rate       string `json:"rate,omitempty" jsonschema:"Percent, e.g. 2"`
	SlipNumber string `json:"slip_number,omitempty" jsonschema:"Withholding slip (bukti potong) number"`
	SlipDate   string `json:"slip_date,omitempty"`
}

type mcpPaymentIn struct {
	InvoiceID     string             `json:"invoice_id,omitempty" jsonschema:"Invoice id"`
	InvoiceNumber string             `json:"invoice_number,omitempty" jsonschema:"Invoice number, if id is not known"`
	Date          string             `json:"date,omitempty" jsonschema:"Payment date; default today"`
	Amount        string             `json:"amount,omitempty" jsonschema:"Receivable settled; default the whole balance"`
	AccountID     string             `json:"account_id,omitempty" jsonschema:"Cash/bank account id; default the bank_default mapping"`
	Method        string             `json:"payment_method,omitempty" jsonschema:"cash, bank_transfer, qris, ...; default bank_transfer"`
	BankCharges   string             `json:"bank_charges,omitempty"`
	Withholdings  []mcpWithholdingIn `json:"withholdings,omitempty"`
	Reference     string             `json:"reference,omitempty"`
}

func mcpRecordPayment(ctx context.Context, d *app.Deps, in mcpPaymentIn) (*Payment, error) {
	inv, err := mcpGetInvoice(ctx, d, mcpGetIn{ID: in.InvoiceID, Number: in.InvoiceNumber})
	if err != nil {
		return nil, err
	}
	date, err := mcpDate("date", in.Date, today())
	if err != nil {
		return nil, err
	}
	amount, err := parseAmount("amount", in.Amount)
	if err != nil {
		return nil, err
	}
	if amount.IsZero() {
		amount = inv.Balance
	}
	charges, err := parseAmount("bank_charges", in.BankCharges)
	if err != nil {
		return nil, err
	}
	p := &Payment{Date: datex.Of(date), ContactID: inv.ContactID, PaymentMethod: in.Method, BankCharges: charges, Reference: in.Reference,
		Lines: []PaymentLine{{InvoiceID: inv.ID, Amount: amount}}}
	if v, err := uuid.Parse(in.AccountID); err == nil {
		p.AccountID = &v
	}
	for _, w := range in.Withholdings {
		wh := Withholding{Kind: strings.ToUpper(w.Kind), SlipNumber: w.SlipNumber}
		if wh.Kind != tax.KindPPH23 && wh.Kind != tax.KindPPH4_2 && wh.Kind != tax.KindPPH22 {
			return nil, httpjson.Invalid(map[string]string{"withholdings.kind": "invalid"})
		}
		if wh.Amount, err = parseAmount("withholdings.amount", w.Amount); err != nil {
			return nil, err
		}
		if wh.Rate, err = parseAmount("withholdings.rate", w.Rate); err != nil {
			return nil, err
		}
		if w.SlipDate != "" {
			sd, err := mcpDate("withholdings.slip_date", w.SlipDate, time.Time{})
			if err != nil {
				return nil, err
			}
			wh.SlipDate = datex.Of(sd)
		}
		p.Lines[0].Withholdings = append(p.Lines[0].Withholdings, wh)
	}
	if err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error { return SavePayment(ctx, tx, p) }); err != nil {
		return nil, err
	}
	return GetPayment(ctx, d.Pool, p.ID)
}

// docID resolves a document of table by id, or by number when id is empty.
// Both are scoped to the business in ctx.
func docID(ctx context.Context, q dbx.Querier, table, id, number string) (uuid.UUID, error) {
	if v := strings.TrimSpace(id); v != "" {
		u, err := uuid.Parse(v)
		if err != nil {
			return u, httpjson.Invalid(map[string]string{"id": "invalid"})
		}
		return u, nil
	}
	if strings.TrimSpace(number) == "" {
		return uuid.Nil, httpjson.Invalid(map[string]string{"id": "required"})
	}
	var u uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM `+table+` WHERE business_id = $1 AND number = $2`, tenancy.From(ctx).ID, strings.TrimSpace(number)).Scan(&u)
	if dbx.IsNoRows(err) {
		return u, httpjson.ErrNotFound
	}
	return u, err
}

type mcpDocRef struct {
	ID     string `json:"id,omitempty" jsonschema:"Document id"`
	Number string `json:"number,omitempty" jsonschema:"Document number, if id is not known"`
}

// The void tools run the same service functions as the HTTP void handlers
// (which own the lock-date check, the void rules and the audit entry) in
// their own transaction.

func mcpVoidInvoice(ctx context.Context, d *app.Deps, in mcpDocRef) (*Invoice, error) {
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if id, err = docID(ctx, tx, "sales_invoices", in.ID, in.Number); err != nil {
			return err
		}
		return VoidInvoice(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return mcpGetInvoice(ctx, d, mcpGetIn{ID: id.String()})
}

func mcpVoidPayment(ctx context.Context, d *app.Deps, in mcpDocRef) (*Payment, error) {
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if id, err = docID(ctx, tx, "sales_payments", in.ID, in.Number); err != nil {
			return err
		}
		return VoidPayment(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return GetPayment(ctx, d.Pool, id)
}

type mcpDepositIn struct {
	ContactID   string `json:"contact_id" jsonschema:"Contact id of the customer"`
	Date        string `json:"date,omitempty" jsonschema:"Date received YYYY-MM-DD; default today"`
	Amount      string `json:"amount" jsonschema:"Amount received in IDR, decimal string"`
	AccountID   string `json:"account_id,omitempty" jsonschema:"Cash/bank account id the money landed in; default the bank_default mapping"`
	AccountCode string `json:"account_code,omitempty" jsonschema:"Cash/bank account code instead of account_id, e.g. 1-1101"`
	Notes       string `json:"notes,omitempty"`
}

func mcpCreateDeposit(ctx context.Context, d *app.Deps, in mcpDepositIn) (*Deposit, error) {
	cid, err := uuid.Parse(strings.TrimSpace(in.ContactID))
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"contact_id": "required"})
	}
	date, err := mcpDate("date", in.Date, today())
	if err != nil {
		return nil, err
	}
	amount, err := parseAmount("amount", in.Amount)
	if err != nil {
		return nil, err
	}
	x := &Deposit{Date: datex.Of(date), ContactID: cid, Amount: amount, Notes: in.Notes}
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		if v := strings.TrimSpace(in.AccountID); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return httpjson.Invalid(map[string]string{"account_id": "invalid"})
			}
			x.AccountID = &id
		} else if code := strings.TrimSpace(in.AccountCode); code != "" {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE business_id = $1 AND code = $2`, tenancy.From(ctx).ID, code).Scan(&id); err != nil {
				return httpjson.Invalid(map[string]string{"account_code": "not_found"})
			}
			x.AccountID = &id
		}
		return CreateDeposit(ctx, tx, x)
	})
	if err != nil {
		return nil, err
	}
	return GetDeposit(ctx, d.Pool, x.ID)
}

type mcpApplyDepositIn struct {
	DepositID     string `json:"deposit_id,omitempty" jsonschema:"Deposit id"`
	DepositNumber string `json:"deposit_number,omitempty" jsonschema:"Deposit number, if id is not known"`
	InvoiceID     string `json:"invoice_id,omitempty" jsonschema:"Invoice id"`
	InvoiceNumber string `json:"invoice_number,omitempty" jsonschema:"Invoice number, if id is not known"`
	Amount        string `json:"amount,omitempty" jsonschema:"Amount to apply; default the smaller of the invoice balance and the deposit balance"`
	Date          string `json:"date,omitempty" jsonschema:"Application date YYYY-MM-DD; default today"`
}

func mcpApplyDeposit(ctx context.Context, d *app.Deps, in mcpApplyDepositIn) (*Deposit, error) {
	date, err := mcpDate("date", in.Date, today())
	if err != nil {
		return nil, err
	}
	amount, err := parseAmount("amount", in.Amount)
	if err != nil {
		return nil, err
	}
	var depID uuid.UUID
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		depID, err = docID(ctx, tx, "sales_deposits", in.DepositID, in.DepositNumber)
		if err != nil {
			return renameField(err, "deposit_id")
		}
		invID, err := docID(ctx, tx, "sales_invoices", in.InvoiceID, in.InvoiceNumber)
		if err != nil {
			if err == httpjson.ErrNotFound {
				return httpjson.Invalid(map[string]string{"invoice_id": "not_found"})
			}
			return renameField(err, "invoice_id")
		}
		_, err = ApplyDeposit(ctx, tx, depID, invID, date, amount)
		return err
	})
	if err != nil {
		return nil, err
	}
	return GetDeposit(ctx, d.Pool, depID)
}

// renameField moves a docID validation error from "id" to field.
func renameField(err error, field string) error {
	if he, ok := err.(*httpjson.Error); ok && he.Fields != nil {
		if code, ok := he.Fields["id"]; ok {
			return httpjson.Invalid(map[string]string{field: code})
		}
	}
	return err
}

func mcpVoidDeposit(ctx context.Context, d *app.Deps, in mcpDocRef) (*Deposit, error) {
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if id, err = docID(ctx, tx, "sales_deposits", in.ID, in.Number); err != nil {
			return err
		}
		return VoidDeposit(ctx, tx, id)
	})
	if err != nil {
		return nil, err
	}
	return GetDeposit(ctx, d.Pool, id)
}

// lineField names a field of line i, as the HTTP handlers do: lines.0.qty.
func lineField(i int, f string) string { return "lines." + strconv.Itoa(i) + "." + f }
