package sales

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// PaymentMethods are the accepted payment_method values.
var PaymentMethods = []string{"cash", "bank_transfer", "cheque", "giro", "qris", "virtual_account", "ewallet", "debit_card", "credit_card", "edc", "other"}

// Withholding is PPh the customer withheld from a payment: for us a prepaid
// tax (pph23_prepaid, pph42_prepaid, pph22_prepaid, per tax.DefaultAccountKeys
// Sales side), backed by the customer's withholding slip (bukti potong).
type Withholding struct {
	ID         uuid.UUID  `json:"id"`
	TaxID      *uuid.UUID `json:"tax_id"` // a PPh tax of the master; else give kind
	Kind       string     `json:"kind"`   // PPH23, PPH4_2, PPH22
	Rate       money.D    `json:"rate"`
	Base       money.D    `json:"base"`   // default: the invoice DPP
	Amount     money.D    `json:"amount"` // default: floor(base × rate)
	AccountID  uuid.UUID  `json:"account_id"`
	SlipNumber string     `json:"slip_number"`
	SlipDate   datex.Date `json:"slip_date"`
}

// PaymentLine settles one invoice. Amount is the receivable cleared on it:
// the cash for it plus the PPh withheld.
type PaymentLine struct {
	ID            uuid.UUID     `json:"id"`
	InvoiceID     uuid.UUID     `json:"invoice_id"`
	InvoiceNumber string        `json:"invoice_number"`
	Amount        money.D       `json:"amount"`
	Withholding   money.D       `json:"withholding"`
	Withholdings  []Withholding `json:"withholdings"`
}

// Payment is a customer payment (penerimaan) for one or more invoices.
// Amount is the cash received; when omitted it is the receivable cleared
// minus withholding and bank charges. Anything received beyond the
// invoices becomes a customer deposit (overpayment).
type Payment struct {
	ID            uuid.UUID     `json:"id"`
	Number        string        `json:"number"`
	Date          datex.Date    `json:"date"`
	ContactID     uuid.UUID     `json:"contact_id"`
	ContactName   string        `json:"contact_name"`
	AccountID     *uuid.UUID    `json:"account_id"` // default: bank_default
	PaymentMethod string        `json:"payment_method"`
	Amount        *money.D      `json:"amount"`
	Applied       money.D       `json:"applied"`
	Withholding   money.D       `json:"withholding"`
	BankCharges   money.D       `json:"bank_charges"`
	Overpayment   money.D       `json:"overpayment"`
	DepositID     *uuid.UUID    `json:"deposit_id"`
	Reference     string        `json:"reference"`
	Notes         string        `json:"notes"`
	State         string        `json:"state"`
	Lines         []PaymentLine `json:"lines"`
	// SendReceipt (request only) emails a payment receipt to the customer.
	SendReceipt bool `json:"send_receipt,omitempty"`
}

func validMethod(m string) bool {
	for _, x := range PaymentMethods {
		if x == m {
			return true
		}
	}
	return false
}

// SavePayment records a payment and posts it: Dr cash/bank, Dr PPh prepaid,
// Dr bank charges / Cr AR per invoice, Cr sales_deposit for an overpayment.
func SavePayment(ctx context.Context, q dbx.Querier, p *Payment) error {
	f := map[string]string{}
	if p.Date.IsZero() {
		f["date"] = "required"
	}
	if p.ContactID == uuid.Nil {
		f["contact_id"] = "required"
	}
	if p.PaymentMethod == "" {
		p.PaymentMethod = "bank_transfer"
	}
	if !validMethod(p.PaymentMethod) {
		f["payment_method"] = "invalid"
	}
	if p.BankCharges.IsNegative() {
		f["bank_charges"] = "negative"
	}
	if len(p.Lines) == 0 && (p.Amount == nil || !p.Amount.IsPositive()) {
		f["lines"] = "required"
	}
	for i, l := range p.Lines {
		if !l.Amount.IsPositive() {
			f[fmt.Sprintf("lines.%d.amount", i)] = "must_be_positive"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, p.Date.Time); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	c, err := contacts.Get(ctx, q, b.ID, p.ContactID)
	if err != nil {
		return httpjson.Invalid(map[string]string{"contact_id": "not_found"})
	}
	p.ContactName = c.Name
	if p.AccountID == nil {
		id, err := ledger.Mapped(ctx, q, "bank_default")
		if err != nil {
			return err
		}
		p.AccountID = &id
	}
	if err := checkAccount(ctx, q, *p.AccountID, "account_id", true); err != nil {
		return err
	}
	p.Applied, p.Withholding = money.Zero, money.Zero
	seen := map[uuid.UUID]bool{}
	for i := range p.Lines {
		l := &p.Lines[i]
		fld := fmt.Sprintf("lines.%d.", i)
		if seen[l.InvoiceID] {
			return httpjson.Invalid(map[string]string{fld + "invoice_id": "duplicate"})
		}
		seen[l.InvoiceID] = true
		var contactID uuid.UUID
		var state string
		var total, paid, dpp money.D
		err := q.QueryRow(ctx, `SELECT number, contact_id, state, total, paid_amount, dpp FROM sales_invoices WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, l.InvoiceID).
			Scan(&l.InvoiceNumber, &contactID, &state, &total, &paid, &dpp)
		if dbx.IsNoRows(err) {
			return httpjson.Invalid(map[string]string{fld + "invoice_id": "not_found"})
		}
		if err != nil {
			return err
		}
		if state != "posted" || contactID != p.ContactID {
			return httpjson.Invalid(map[string]string{fld + "invoice_id": "not_payable"})
		}
		if l.Amount.GreaterThan(total.Sub(paid)) {
			return httpjson.Invalid(map[string]string{fld + "amount": "exceeds_balance"})
		}
		l.Withholding = money.Zero
		for j := range l.Withholdings {
			wh := &l.Withholdings[j]
			wf := fmt.Sprintf("%swithholdings.%d.", fld, j)
			if wh.TaxID != nil {
				rows, err := tax.Load(ctx, q, []uuid.UUID{*wh.TaxID}, time.Time{}, wf+"tax_id")
				if err != nil {
					return err
				}
				t := rows[*wh.TaxID]
				if !t.IsWithholding {
					return httpjson.Invalid(map[string]string{wf + "tax_id": "not_withholding"})
				}
				wh.Kind = t.Kind
				if wh.Rate.IsZero() {
					wh.Rate = t.Rate
				}
				if wh.AccountID, err = tax.SalesAccount(ctx, q, t); err != nil {
					return err
				}
			} else {
				key := tax.DefaultAccountKeys[wh.Kind].Sales
				if key == "" || tax.IsVAT(wh.Kind) {
					return httpjson.Invalid(map[string]string{wf + "kind": "invalid"})
				}
				if wh.AccountID, err = ledger.Mapped(ctx, q, key); err != nil {
					return err
				}
			}
			if wh.Kind != tax.KindPPH23 && wh.Kind != tax.KindPPH4_2 && wh.Kind != tax.KindPPH22 {
				return httpjson.Invalid(map[string]string{wf + "kind": "invalid"})
			}
			if wh.Base.IsZero() {
				wh.Base = dpp
			}
			if wh.Amount.IsZero() {
				wh.Amount = money.Floor0(money.Pct(wh.Base, wh.Rate))
			}
			if !wh.Amount.IsPositive() {
				return httpjson.Invalid(map[string]string{wf + "amount": "must_be_positive"})
			}
			l.Withholding = l.Withholding.Add(wh.Amount)
		}
		if l.Withholding.GreaterThan(l.Amount) {
			return httpjson.Invalid(map[string]string{fld + "withholdings": "exceeds_amount"})
		}
		p.Applied = p.Applied.Add(l.Amount)
		p.Withholding = p.Withholding.Add(l.Withholding)
	}
	netCash := p.Applied.Sub(p.Withholding).Sub(p.BankCharges)
	if p.Amount == nil {
		v := netCash
		p.Amount = &v
	}
	p.Overpayment = p.Amount.Sub(netCash)
	if p.Amount.IsNegative() || p.Overpayment.IsNegative() {
		return httpjson.Invalid(map[string]string{"amount": "less_than_applied"})
	}
	if p.Number, err = numbering.Next(ctx, q, b.ID, "sales_payment", p.Date.Time); err != nil {
		return err
	}
	p.State = "posted"
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	if err := q.QueryRow(ctx, `
		INSERT INTO sales_payments (business_id, number, date, contact_id, account_id, payment_method, amount, applied, withholding, bank_charges, overpayment, reference, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		b.ID, p.Number, p.Date.Time, p.ContactID, *p.AccountID, p.PaymentMethod, *p.Amount, p.Applied, p.Withholding, p.BankCharges, p.Overpayment,
		p.Reference, p.Notes, createdBy).Scan(&p.ID); err != nil {
		return err
	}
	cid := p.ContactID
	desc := p.Number + " " + p.ContactName
	ar, err := arAccount(ctx, q, c.ArAccountID)
	if err != nil {
		return err
	}
	gl := []ledger.Line{ledger.Dr(*p.AccountID, *p.Amount, desc)}
	if p.BankCharges.IsPositive() {
		acct, err := ledger.Mapped(ctx, q, "bank_charges")
		if err != nil {
			return err
		}
		gl = append(gl, ledger.Dr(acct, p.BankCharges, desc))
	}
	for i := range p.Lines {
		l := &p.Lines[i]
		if err := q.QueryRow(ctx, `INSERT INTO sales_payment_lines (business_id, payment_id, invoice_id, amount, withholding) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			b.ID, p.ID, l.InvoiceID, l.Amount, l.Withholding).Scan(&l.ID); err != nil {
			return err
		}
		for j := range l.Withholdings {
			wh := &l.Withholdings[j]
			if err := q.QueryRow(ctx, `
				INSERT INTO sales_withholdings (business_id, payment_id, payment_line_id, invoice_id, tax_id, kind, rate, base, amount, account_id, slip_number, slip_date)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
				b.ID, p.ID, l.ID, l.InvoiceID, wh.TaxID, wh.Kind, wh.Rate, wh.Base, wh.Amount, wh.AccountID, wh.SlipNumber, wh.SlipDate.Ptr()).Scan(&wh.ID); err != nil {
				return err
			}
			gl = append(gl, ledger.Dr(wh.AccountID, wh.Amount, desc+" "+wh.Kind+" "+l.InvoiceNumber))
		}
		gl = append(gl, ledger.Cr(ar, l.Amount, desc+" "+l.InvoiceNumber).WithContact(&cid))
	}
	if p.Overpayment.IsPositive() {
		acct, err := ledger.Mapped(ctx, q, "sales_deposit")
		if err != nil {
			return err
		}
		gl = append(gl, ledger.Cr(acct, p.Overpayment, desc+" kelebihan bayar").WithContact(&cid))
		dep, err := insertDeposit(ctx, q, p.Date.Time, p.ContactID, nil, &p.ID, nil, p.Overpayment, "Kelebihan bayar "+p.Number)
		if err != nil {
			return err
		}
		p.DepositID = &dep
	}
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: p.Date.Time, SourceType: SourcePayment, SourceID: &p.ID, SourceNumber: p.Number,
		Memo: "Penerimaan " + p.Number, Lines: gl}); err != nil {
		return err
	}
	for _, l := range p.Lines {
		if err := refreshPaid(ctx, q, l.InvoiceID); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "sales_payment", EntityID: p.ID, Summary: p.Number + " Rp" + p.Amount.StringFixed(0)})
}

// GetPayment loads a payment with its lines and withholdings.
func GetPayment(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Payment, error) {
	b := tenancy.From(ctx)
	p := &Payment{}
	var amount money.D
	var acct uuid.UUID
	err := q.QueryRow(ctx, `
		SELECT h.id, h.number, h.date, h.contact_id, c.name, h.account_id, h.payment_method, h.amount, h.applied, h.withholding, h.bank_charges,
		       h.overpayment, h.reference, h.notes, h.state, (SELECT id FROM sales_deposits d WHERE d.payment_id = h.id LIMIT 1)
		FROM sales_payments h JOIN contacts c ON c.id = h.contact_id WHERE h.business_id = $1 AND h.id = $2`, b.ID, id).
		Scan(&p.ID, &p.Number, &p.Date.Time, &p.ContactID, &p.ContactName, &acct, &p.PaymentMethod, &amount, &p.Applied, &p.Withholding,
			&p.BankCharges, &p.Overpayment, &p.Reference, &p.Notes, &p.State, &p.DepositID)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Amount, p.AccountID = &amount, &acct
	rows, err := q.Query(ctx, `SELECT l.id, l.invoice_id, i.number, l.amount, l.withholding FROM sales_payment_lines l JOIN sales_invoices i ON i.id = l.invoice_id
		WHERE l.payment_id = $1 ORDER BY i.number`, id)
	if err != nil {
		return nil, err
	}
	p.Lines = []PaymentLine{}
	idx := map[uuid.UUID]int{}
	for rows.Next() {
		var l PaymentLine
		if err := rows.Scan(&l.ID, &l.InvoiceID, &l.InvoiceNumber, &l.Amount, &l.Withholding); err != nil {
			rows.Close()
			return nil, err
		}
		l.Withholdings = []Withholding{}
		idx[l.ID] = len(p.Lines)
		p.Lines = append(p.Lines, l)
	}
	rows.Close()
	rows, err = q.Query(ctx, `SELECT id, payment_line_id, tax_id, kind, rate, base, amount, account_id, slip_number, slip_date FROM sales_withholdings WHERE payment_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var wh Withholding
		var lineID uuid.UUID
		var sd *time.Time
		if err := rows.Scan(&wh.ID, &lineID, &wh.TaxID, &wh.Kind, &wh.Rate, &wh.Base, &wh.Amount, &wh.AccountID, &wh.SlipNumber, &sd); err != nil {
			return nil, err
		}
		if sd != nil {
			wh.SlipDate = datex.Of(*sd)
		}
		i := idx[lineID]
		p.Lines[i].Withholdings = append(p.Lines[i].Withholdings, wh)
	}
	return p, rows.Err()
}

// VoidPayment reverses a payment. Refused when its overpayment deposit was
// already applied. A claim settled by it goes back to pending.
func VoidPayment(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, state string
	var date time.Time
	err := q.QueryRow(ctx, `SELECT number, date, state FROM sales_payments WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).Scan(&number, &date, &state)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	if state == "void" {
		return httpjson.Conflict("document_void", "this payment is already void")
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	var applied bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sales_deposit_applications a JOIN sales_deposits d ON d.id = a.deposit_id
		WHERE d.payment_id = $1 AND a.state = 'posted')`, id).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return httpjson.Conflict("deposit_applied", "the overpayment of this payment was applied to an invoice; void that first")
	}
	if err := ledger.ReverseSource(ctx, q, SourcePayment, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_payments SET state = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_deposits SET state = 'void' WHERE payment_id = $1`, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE payment_claims SET status = 'pending', payment_id = NULL, reviewed_at = NULL, reviewed_by = NULL WHERE payment_id = $1`, id); err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT invoice_id FROM sales_payment_lines WHERE payment_id = $1`, id)
	if err != nil {
		return err
	}
	var invs []uuid.UUID
	for rows.Next() {
		var v uuid.UUID
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		invs = append(invs, v)
	}
	rows.Close()
	for _, v := range invs {
		if err := refreshPaid(ctx, q, v); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "sales_payment", EntityID: id, Summary: number})
}

// ---- deposits ----

func insertDeposit(ctx context.Context, q dbx.Querier, date time.Time, contactID uuid.UUID, account, payment, ret *uuid.UUID, amount money.D, notes string) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	number, err := numbering.Next(ctx, q, b.ID, "sales_deposit", date)
	if err != nil {
		return uuid.Nil, err
	}
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	var id uuid.UUID
	err = q.QueryRow(ctx, `INSERT INTO sales_deposits (business_id, number, date, contact_id, account_id, payment_id, return_id, amount, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, b.ID, number, date, contactID, account, payment, ret, amount, notes, createdBy).Scan(&id)
	return id, err
}

// Deposit is a customer down payment or credit.
type Deposit struct {
	ID           uuid.UUID     `json:"id"`
	Number       string        `json:"number"`
	Date         datex.Date    `json:"date"`
	ContactID    uuid.UUID     `json:"contact_id"`
	ContactName  string        `json:"contact_name"`
	AccountID    *uuid.UUID    `json:"account_id"`
	PaymentID    *uuid.UUID    `json:"payment_id"`
	ReturnID     *uuid.UUID    `json:"return_id"`
	Amount       money.D       `json:"amount"`
	Applied      money.D       `json:"applied"`
	Balance      money.D       `json:"balance"`
	Notes        string        `json:"notes"`
	State        string        `json:"state"`
	Applications []Application `json:"applications"`
}

// Application is a deposit applied to an invoice.
type Application struct {
	ID            uuid.UUID  `json:"id"`
	InvoiceID     uuid.UUID  `json:"invoice_id"`
	InvoiceNumber string     `json:"invoice_number"`
	Date          datex.Date `json:"date"`
	Amount        money.D    `json:"amount"`
	State         string     `json:"state"`
}

// CreateDeposit records a down payment received: Dr cash/bank / Cr sales_deposit.
func CreateDeposit(ctx context.Context, q dbx.Querier, x *Deposit) error {
	f := map[string]string{}
	if x.Date.IsZero() {
		f["date"] = "required"
	}
	if x.ContactID == uuid.Nil {
		f["contact_id"] = "required"
	}
	if !x.Amount.IsPositive() {
		f["amount"] = "must_be_positive"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, x.Date.Time); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	c, err := contacts.Get(ctx, q, b.ID, x.ContactID)
	if err != nil {
		return httpjson.Invalid(map[string]string{"contact_id": "not_found"})
	}
	if x.AccountID == nil {
		id, err := ledger.Mapped(ctx, q, "bank_default")
		if err != nil {
			return err
		}
		x.AccountID = &id
	}
	if err := checkAccount(ctx, q, *x.AccountID, "account_id", true); err != nil {
		return err
	}
	x.Amount = money.Round2(x.Amount)
	if x.ID, err = insertDeposit(ctx, q, x.Date.Time, x.ContactID, x.AccountID, nil, nil, x.Amount, x.Notes); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT number FROM sales_deposits WHERE id = $1`, x.ID).Scan(&x.Number); err != nil {
		return err
	}
	dep, err := ledger.Mapped(ctx, q, "sales_deposit")
	if err != nil {
		return err
	}
	cid := x.ContactID
	desc := x.Number + " " + c.Name
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: x.Date.Time, SourceType: SourceDeposit, SourceID: &x.ID, SourceNumber: x.Number,
		Memo: "Uang muka penjualan " + x.Number, Lines: []ledger.Line{ledger.Dr(*x.AccountID, x.Amount, desc), ledger.Cr(dep, x.Amount, desc).WithContact(&cid)}}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "sales_deposit", EntityID: x.ID, Summary: x.Number + " Rp" + x.Amount.StringFixed(0)})
}

// GetDeposit loads a deposit with its applications and balance.
func GetDeposit(ctx context.Context, q dbx.Querier, id uuid.UUID) (*Deposit, error) {
	x := &Deposit{}
	err := q.QueryRow(ctx, `
		SELECT d.id, d.number, d.date, d.contact_id, c.name, d.account_id, d.payment_id, d.return_id, d.amount, d.notes, d.state,
		       COALESCE((SELECT sum(amount) FROM sales_deposit_applications a WHERE a.deposit_id = d.id AND a.state = 'posted'), 0)
		FROM sales_deposits d JOIN contacts c ON c.id = d.contact_id WHERE d.business_id = $1 AND d.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&x.ID, &x.Number, &x.Date.Time, &x.ContactID, &x.ContactName, &x.AccountID, &x.PaymentID, &x.ReturnID, &x.Amount, &x.Notes, &x.State, &x.Applied)
	if dbx.IsNoRows(err) {
		return nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Balance = x.Amount.Sub(x.Applied)
	rows, err := q.Query(ctx, `SELECT a.id, a.invoice_id, i.number, a.date, a.amount, a.state FROM sales_deposit_applications a
		JOIN sales_invoices i ON i.id = a.invoice_id WHERE a.deposit_id = $1 ORDER BY a.date, a.created_at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	x.Applications = []Application{}
	for rows.Next() {
		var a Application
		if err := rows.Scan(&a.ID, &a.InvoiceID, &a.InvoiceNumber, &a.Date.Time, &a.Amount, &a.State); err != nil {
			return nil, err
		}
		x.Applications = append(x.Applications, a)
	}
	return x, rows.Err()
}

// ApplyDeposit applies a deposit to an invoice of the same customer:
// Dr sales_deposit / Cr AR.
func ApplyDeposit(ctx context.Context, q dbx.Querier, depositID, invoiceID uuid.UUID, date time.Time, amount money.D) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	if date.IsZero() {
		date = today()
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return uuid.Nil, err
	}
	if _, err := q.Exec(ctx, `SELECT 1 FROM sales_deposits WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, depositID); err != nil {
		return uuid.Nil, err
	}
	dep, err := GetDeposit(ctx, q, depositID)
	if err != nil {
		return uuid.Nil, err
	}
	if dep.State != "posted" {
		return uuid.Nil, httpjson.Conflict("document_void", "this deposit is void")
	}
	var contactID uuid.UUID
	var state, number string
	var total, paid money.D
	err = q.QueryRow(ctx, `SELECT number, contact_id, state, total, paid_amount FROM sales_invoices WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, invoiceID).
		Scan(&number, &contactID, &state, &total, &paid)
	if dbx.IsNoRows(err) {
		return uuid.Nil, httpjson.Invalid(map[string]string{"invoice_id": "not_found"})
	}
	if err != nil {
		return uuid.Nil, err
	}
	if state != "posted" || contactID != dep.ContactID {
		return uuid.Nil, httpjson.Invalid(map[string]string{"invoice_id": "not_payable"})
	}
	bal := total.Sub(paid)
	if amount.IsZero() {
		amount = decimal.Min(bal, dep.Balance)
	}
	if !amount.IsPositive() || amount.GreaterThan(bal) || amount.GreaterThan(dep.Balance) {
		return uuid.Nil, httpjson.Invalid(map[string]string{"amount": "exceeds_balance"})
	}
	var id uuid.UUID
	if err := q.QueryRow(ctx, `INSERT INTO sales_deposit_applications (business_id, deposit_id, invoice_id, date, amount) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		b.ID, depositID, invoiceID, date, amount).Scan(&id); err != nil {
		return uuid.Nil, err
	}
	c, err := contacts.Get(ctx, q, b.ID, dep.ContactID)
	if err != nil {
		return uuid.Nil, err
	}
	ar, err := arAccount(ctx, q, c.ArAccountID)
	if err != nil {
		return uuid.Nil, err
	}
	depAcct, err := ledger.Mapped(ctx, q, "sales_deposit")
	if err != nil {
		return uuid.Nil, err
	}
	cid := dep.ContactID
	desc := dep.Number + " -> " + number
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: date, SourceType: SourceApplication, SourceID: &id, SourceNumber: dep.Number,
		Memo: "Pemakaian uang muka " + desc, Lines: []ledger.Line{ledger.Dr(depAcct, amount, desc).WithContact(&cid), ledger.Cr(ar, amount, desc).WithContact(&cid)}}); err != nil {
		return uuid.Nil, err
	}
	if err := refreshPaid(ctx, q, invoiceID); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "sales_deposit_application", EntityID: id, Summary: desc + " Rp" + amount.StringFixed(0)})
}

// VoidApplication reverses a deposit application.
func VoidApplication(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	var invoiceID uuid.UUID
	var date time.Time
	var state string
	err := q.QueryRow(ctx, `SELECT invoice_id, date, state FROM sales_deposit_applications WHERE business_id = $1 AND id = $2 FOR UPDATE`, tenancy.From(ctx).ID, id).
		Scan(&invoiceID, &date, &state)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	if state == "void" {
		return httpjson.Conflict("document_void", "already void")
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceApplication, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_deposit_applications SET state = 'void' WHERE id = $1`, id); err != nil {
		return err
	}
	if err := refreshPaid(ctx, q, invoiceID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "sales_deposit_application", EntityID: id})
}

// VoidDeposit voids a down payment that was not applied. Deposits made by a
// payment or a return are voided with that document.
func VoidDeposit(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	dep, err := GetDeposit(ctx, q, id)
	if err != nil {
		return err
	}
	if dep.State == "void" {
		return httpjson.Conflict("document_void", "already void")
	}
	if dep.PaymentID != nil || dep.ReturnID != nil {
		return httpjson.Conflict("void_source_document", "void the payment or return that created this credit instead")
	}
	if dep.Applied.IsPositive() {
		return httpjson.Conflict("deposit_applied", "this deposit was applied to invoices; void those applications first")
	}
	if err := tenancy.CheckLockDate(ctx, dep.Date.Time); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceDeposit, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE sales_deposits SET state = 'void' WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "sales_deposit", EntityID: id, Summary: dep.Number})
}

// ---- handlers ----

func (h *handlers) listPayments(w http.ResponseWriter, r *http.Request) error {
	p, err := parseList(r)
	if err != nil {
		return err
	}
	args := []any{tenancy.From(r.Context()).ID}
	where := p.where("h", &args)
	args = append(args, p.limit, p.offset)
	rows, err := h.d.Pool.Query(r.Context(), fmt.Sprintf(`
		SELECT h.id, h.number, h.date, h.contact_id, c.name, h.payment_method, h.amount, h.applied, h.withholding, h.overpayment, h.state
		FROM sales_payments h JOIN contacts c ON c.id = h.contact_id
		WHERE h.business_id = $1%s ORDER BY h.date DESC, h.number DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type row struct {
		ID            uuid.UUID  `json:"id"`
		Number        string     `json:"number"`
		Date          datex.Date `json:"date"`
		ContactID     uuid.UUID  `json:"contact_id"`
		ContactName   string     `json:"contact_name"`
		PaymentMethod string     `json:"payment_method"`
		Amount        money.D    `json:"amount"`
		Applied       money.D    `json:"applied"`
		Withholding   money.D    `json:"withholding"`
		Overpayment   money.D    `json:"overpayment"`
		State         string     `json:"state"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Number, &x.Date.Time, &x.ContactID, &x.ContactName, &x.PaymentMethod, &x.Amount, &x.Applied, &x.Withholding, &x.Overpayment, &x.State); err != nil {
			return err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) createPayment(w http.ResponseWriter, r *http.Request) error {
	var p Payment
	if err := httpjson.Decode(r, &p); err != nil {
		return err
	}
	err := h.tx(r, func(tx pgx.Tx) error {
		if err := SavePayment(r.Context(), tx, &p); err != nil {
			return err
		}
		if p.SendReceipt {
			return h.sendReceipt(r.Context(), tx, p.ID, true)
		}
		return nil
	})
	if err != nil {
		return err
	}
	x, err := GetPayment(r.Context(), h.d.Pool, p.ID)
	if err != nil {
		return err
	}
	httpjson.Created(w, x)
	return nil
}

func (h *handlers) getPayment(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	x, err := GetPayment(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, x)
	return nil
}

func (h *handlers) voidPayment(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidPayment(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.getPayment(w, r)
}

func (h *handlers) listDeposits(w http.ResponseWriter, r *http.Request) error {
	p, err := parseList(r)
	if err != nil {
		return err
	}
	args := []any{tenancy.From(r.Context()).ID}
	where := ""
	if p.contactID != nil {
		args = append(args, *p.contactID)
		where = " AND d.contact_id = $2"
	}
	if p.search != "" {
		args = append(args, "%"+p.search+"%")
		n := strconv.Itoa(len(args))
		where += " AND (d.number ILIKE $" + n + " OR d.notes ILIKE $" + n + " OR EXISTS (SELECT 1 FROM contacts c WHERE c.id = d.contact_id AND c.name ILIKE $" + n + "))"
	}
	if r.URL.Query().Get("open") == "true" {
		where += " AND d.state = 'posted' AND d.amount > COALESCE((SELECT sum(amount) FROM sales_deposit_applications a WHERE a.deposit_id = d.id AND a.state = 'posted'), 0)"
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT d.id FROM sales_deposits d WHERE d.business_id = $1`+where+` ORDER BY d.date DESC, d.number DESC LIMIT 500`, args...)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := []*Deposit{}
	for _, id := range ids {
		d, err := GetDeposit(r.Context(), h.d.Pool, id)
		if err != nil {
			return err
		}
		out = append(out, d)
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) createDeposit(w http.ResponseWriter, r *http.Request) error {
	var x Deposit
	if err := httpjson.Decode(r, &x); err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return CreateDeposit(r.Context(), tx, &x) }); err != nil {
		return err
	}
	d, err := GetDeposit(r.Context(), h.d.Pool, x.ID)
	if err != nil {
		return err
	}
	httpjson.Created(w, d)
	return nil
}

func (h *handlers) getDeposit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	d, err := GetDeposit(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, d)
	return nil
}

func (h *handlers) voidDeposit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidDeposit(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.getDeposit(w, r)
}

func (h *handlers) applyDeposit(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		InvoiceID uuid.UUID  `json:"invoice_id"`
		Date      datex.Date `json:"date"`
		Amount    money.D    `json:"amount"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error {
		_, err := ApplyDeposit(r.Context(), tx, id, req.InvoiceID, req.Date.Time, req.Amount)
		return err
	}); err != nil {
		return err
	}
	return h.getDeposit(w, r)
}

func (h *handlers) voidApplication(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidApplication(r.Context(), tx, id) }); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}
