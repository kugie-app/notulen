// Package expenses records spending that is not a stock purchase (PRO-2002):
// rent, utilities, software, petty cash. An expense (EXP) is paid now from a
// cash, bank or credit card account, or later: then it credits accounts
// payable with a due date and is settled by expense payments.
//
// Lines carry an expense account, an amount and taxes. Totals come from
// tax.Calculate (each line is one unit at its amount). PPN masukan is debited
// to the PPN input account when creditable, otherwise added to the line's
// expense account. PPh that we withhold from the payee (PPh 23, PPh 4(2), ...)
// is credited to the tax's purchase account and stored per tax in
// expense_withholdings with the object code, base, rate, amount and the slip
// number and date for the later e-Bupot export.
//
// Posting (source_type "expense"):
//
//	Dr expense account   line DPP (+ PPN when not creditable, + PPnBM)
//	Dr PPN masukan       creditable PPN
//	Cr cash/bank/card    amount due (total − withholding)   or  Cr AP (contact)
//	Cr PPh payable       each withholding
//
// A payment (source_type "expense_payment"): Dr AP (contact) / Cr cash/bank.
package expenses

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/vat"
)

// Source types posted by this package.
const (
	SourceExpense = "expense"
	SourcePayment = "expense_payment"
)

func init() {
	numbering.Prefixes["expense_payment"] = "EXPAY"
}

// LineInput is one expense line.
type LineInput struct {
	AccountID   uuid.UUID       `json:"account_id"`
	Description string          `json:"description"`
	Amount      decimal.Decimal `json:"amount"`
	TaxIDs      []uuid.UUID     `json:"tax_ids"`
	// PPNCreditable defaults to true. false adds the PPN to the expense.
	PPNCreditable *bool `json:"ppn_creditable,omitempty"`
}

// SlipInput sets the withholding slip (bukti potong) for one PPh tax.
type SlipInput struct {
	TaxID      uuid.UUID  `json:"tax_id"`
	SlipNumber string     `json:"slip_number"`
	SlipDate   datex.Date `json:"slip_date"`
}

// Input creates or replaces an expense.
type Input struct {
	Date             datex.Date  `json:"date"`
	ContactID        *uuid.UUID  `json:"contact_id"`
	PayLater         bool        `json:"pay_later"`
	PayFromAccountID *uuid.UUID  `json:"pay_from_account_id"`
	PaymentMethod    string      `json:"payment_method"`
	DueDate          datex.Date  `json:"due_date"`
	PaymentTermsDays *int        `json:"payment_terms_days"`
	PricesIncludeTax bool        `json:"prices_include_tax"`
	TransactionCode  string      `json:"transaction_code"`
	Memo             string      `json:"memo"`
	Lines            []LineInput `json:"lines"`
	Slips            []SlipInput `json:"withholding_slips"`
	AttachmentIDs    []uuid.UUID `json:"attachment_ids"`
	// DepartmentID is whose budget this counts against, if any.
	DepartmentID *uuid.UUID `json:"department_id"`
	// RecurringID is set by the recurring job.
	RecurringID *uuid.UUID `json:"-"`
}

// PaymentMethods accepted on an expense ("" is allowed).
var PaymentMethods = map[string]bool{"": true, "cash": true, "bank_transfer": true, "cheque_giro": true, "credit_card": true, "e_wallet": true, "other": true}

// View is an expense with its lines, withholdings and payments.
type View struct {
	sqlc.Expense
	Lines        []sqlc.ExpenseLine        `json:"lines"`
	Withholdings []sqlc.ExpenseWithholding `json:"withholdings"`
	Payments     []sqlc.ExpensePayment     `json:"payments"`
	Taxes        []tax.TaxAmount           `json:"taxes,omitempty"`
}

// Get loads an expense of the business in ctx.
func Get(ctx context.Context, q dbx.Querier, id uuid.UUID) (View, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	e, err := qs.GetExpense(ctx, sqlc.GetExpenseParams{BusinessID: b.ID, ID: id})
	if err != nil {
		if dbx.IsNoRows(err) {
			return View{}, httpjson.ErrNotFound
		}
		return View{}, err
	}
	v := View{Expense: e}
	if v.Lines, err = qs.ListExpenseLines(ctx, sqlc.ListExpenseLinesParams{BusinessID: b.ID, ExpenseID: id}); err != nil {
		return v, err
	}
	if v.Withholdings, err = qs.ListExpenseWithholdings(ctx, sqlc.ListExpenseWithholdingsParams{BusinessID: b.ID, ExpenseID: id}); err != nil {
		return v, err
	}
	if v.Payments, err = qs.ListExpensePayments(ctx, sqlc.ListExpensePaymentsParams{BusinessID: b.ID, ExpenseID: id}); err != nil {
		return v, err
	}
	return v, nil
}

// checkAccount verifies id is a postable account of the business, in one of
// cats when given.
func checkAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, field string, cats ...string) (sqlc.Account, error) {
	a, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: id})
	if err != nil {
		return a, httpjson.Invalid(map[string]string{field: "not_found"})
	}
	if a.IsHeader || a.IsArchived {
		return a, httpjson.Invalid(map[string]string{field: "header_or_archived"})
	}
	if len(cats) > 0 {
		ok := false
		for _, c := range cats {
			ok = ok || a.Category == c
		}
		if !ok {
			return a, httpjson.Invalid(map[string]string{field: "wrong_account_category"})
		}
	}
	return a, nil
}

// apAccount is the payable account for contact: its override, else "ap".
func apAccount(ctx context.Context, q dbx.Querier, contact *sqlc.Contact) (uuid.UUID, error) {
	if contact != nil && contact.ApAccountID != nil {
		return *contact.ApAccountID, nil
	}
	return ledger.Mapped(ctx, q, "ap")
}

type computed struct {
	calc         tax.Result
	lines        []sqlc.InsertExpenseLineParams
	withholdings []sqlc.InsertExpenseWithholdingParams
	entryLines   []ledger.Line
	contact      *sqlc.Contact
	dueDate      *time.Time
	terms        int32
}

// compute validates in and builds the lines, withholdings and journal lines
// (without the credit to the payment account / AP, which depends on status).
func compute(ctx context.Context, q dbx.Querier, in *Input) (*computed, error) {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if in.Date.IsZero() {
		f["date"] = "required"
	}
	if len(in.Lines) == 0 {
		f["lines"] = "required"
	}
	if !PaymentMethods[in.PaymentMethod] {
		f["payment_method"] = "invalid"
	}
	if in.PayLater && in.ContactID == nil {
		f["contact_id"] = "required_for_pay_later"
	}
	if !in.PayLater && in.PayFromAccountID == nil {
		f["pay_from_account_id"] = "required"
	}
	for i, l := range in.Lines {
		if l.Amount.IsNegative() {
			f["lines."+strconv.Itoa(i)+".amount"] = "negative"
		}
	}
	if len(f) > 0 {
		return nil, httpjson.Invalid(f)
	}
	date := in.Date.Time
	c := &computed{}
	if in.ContactID != nil {
		ct, err := contacts.Get(ctx, q, b.ID, *in.ContactID)
		if err != nil {
			return nil, httpjson.Invalid(map[string]string{"contact_id": "not_found"})
		}
		c.contact = &ct
		if in.TransactionCode == "" {
			in.TransactionCode = ct.PurchaseTransactionCode
		}
	}
	if !in.PayLater {
		if _, err := checkAccount(ctx, q, *in.PayFromAccountID, "pay_from_account_id", "cash_bank", "credit_card"); err != nil {
			return nil, err
		}
	} else {
		in.PayFromAccountID = nil
		terms := int32(0)
		if c.contact != nil {
			terms = c.contact.PaymentTermsDays
		}
		if in.PaymentTermsDays != nil {
			if *in.PaymentTermsDays < 0 {
				return nil, httpjson.Invalid(map[string]string{"payment_terms_days": "negative"})
			}
			terms = int32(*in.PaymentTermsDays)
		}
		c.terms = terms
		due := date.AddDate(0, 0, int(terms))
		if !in.DueDate.IsZero() {
			if in.DueDate.Before(date) {
				return nil, httpjson.Invalid(map[string]string{"due_date": "before_date"})
			}
			due = in.DueDate.Time
		}
		c.dueDate = &due
	}

	// Taxes.
	var allIDs []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, l := range in.Lines {
		for _, id := range l.TaxIDs {
			if !seen[id] {
				seen[id] = true
				allIDs = append(allIDs, id)
			}
		}
	}
	taxes, err := tax.Load(ctx, q, allIDs, date, "lines.tax_ids")
	if err != nil {
		return nil, err
	}
	ti := tax.Input{PricesIncludeTax: in.PricesIncludeTax, TransactionCode: in.TransactionCode}
	for i, l := range in.Lines {
		if _, err := checkAccount(ctx, q, l.AccountID, "lines."+strconv.Itoa(i)+".account_id"); err != nil {
			return nil, err
		}
		li := tax.LineInput{Qty: decimal.NewFromInt(1), UnitPrice: money.Round2(l.Amount)}
		for _, id := range l.TaxIDs {
			li.Taxes = append(li.Taxes, tax.RateOf(taxes[id]))
		}
		ti.Lines = append(ti.Lines, li)
	}
	if err := tax.Validate(ti); err != nil {
		if ie, ok := err.(*tax.InputError); ok {
			return nil, httpjson.Invalid(map[string]string{ie.Field: ie.Code})
		}
		return nil, err
	}
	c.calc = tax.Calculate(ti)

	ppnIn := map[uuid.UUID]uuid.UUID{} // PPN tax id -> account
	for i, l := range in.Lines {
		lr := c.calc.Lines[i]
		creditable := l.PPNCreditable == nil || *l.PPNCreditable
		if c.contact != nil && c.contact.PurchaseTransactionType == "NON_CREDITABLE" {
			creditable = false
		}
		ids := l.TaxIDs
		if ids == nil {
			ids = []uuid.UUID{}
		}
		c.lines = append(c.lines, sqlc.InsertExpenseLineParams{
			BusinessID: b.ID, LineNo: int32(i + 1), AccountID: l.AccountID, Description: strings.TrimSpace(l.Description),
			Amount: money.Round2(l.Amount), TaxIds: ids, PpnCreditable: creditable, Dpp: lr.DPP, Ppn: lr.PPN, Total: lr.Total,
		})
		cost := lr.Total
		if lr.PPN.IsPositive() && creditable && !c.calc.PPNNotCollected {
			var ppnTax sqlc.Tax
			for _, id := range l.TaxIDs {
				if t := taxes[id]; t.Kind == tax.KindPPN && !t.IsWithholding {
					ppnTax = t
				}
			}
			acct, ok := ppnIn[ppnTax.ID]
			if !ok {
				acct, err = tax.PurchaseAccount(ctx, q, ppnTax)
				if err != nil {
					return nil, err
				}
				ppnIn[ppnTax.ID] = acct
			}
			cost = cost.Sub(lr.PPN)
			c.entryLines = append(c.entryLines, ledger.Dr(acct, lr.PPN, "PPN masukan"))
		}
		desc := l.Description
		c.entryLines = append(c.entryLines, ledger.Dr(l.AccountID, cost, desc).WithContact(in.ContactID))
	}

	slips := map[uuid.UUID]SlipInput{}
	for _, s := range in.Slips {
		slips[s.TaxID] = s
	}
	for _, ta := range c.calc.Taxes {
		if !ta.IsWithholding || ta.Amount.IsZero() {
			continue
		}
		t := taxes[ta.TaxID]
		acct, err := tax.PurchaseAccount(ctx, q, t)
		if err != nil {
			return nil, err
		}
		c.entryLines = append(c.entryLines, ledger.Cr(acct, ta.Amount, t.Name).WithContact(in.ContactID))
		s := slips[t.ID]
		c.withholdings = append(c.withholdings, sqlc.InsertExpenseWithholdingParams{
			BusinessID: b.ID, TaxID: t.ID, Kind: t.Kind, ObjectCode: t.PphObjectCode, ObjectName: t.PphObjectName,
			Base: money.Round2(ta.Base), Rate: t.Rate, Amount: ta.Amount, SlipNumber: strings.TrimSpace(s.SlipNumber), SlipDate: s.SlipDate.Ptr(),
		})
	}
	return c, nil
}

// Save creates (id nil) or replaces an expense, posts it and records the
// audit entry. A pay-later expense with live payments can't be edited.
func Save(ctx context.Context, q dbx.Querier, id *uuid.UUID, in Input) (View, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	if err := tenancy.CheckLockDate(ctx, in.Date.Time); err != nil {
		return View{}, err
	}
	var cur sqlc.Expense
	if id != nil {
		var err error
		cur, err = qs.GetExpenseForUpdate(ctx, sqlc.GetExpenseForUpdateParams{BusinessID: b.ID, ID: *id})
		if err != nil {
			return View{}, httpjson.ErrNotFound
		}
		if cur.Status == "void" {
			return View{}, httpjson.Conflict("expense_void", "this expense is void")
		}
		if err := tenancy.CheckLockDate(ctx, cur.Date); err != nil {
			return View{}, err
		}
		paid, err := qs.SumLiveExpensePayments(ctx, sqlc.SumLiveExpensePaymentsParams{BusinessID: b.ID, ExpenseID: *id})
		if err != nil {
			return View{}, err
		}
		if paid.IsPositive() {
			return View{}, httpjson.Conflict("has_payments", "void the payments of this expense before changing it")
		}
	}
	// A department that was archived since stays on the expenses it was on, and on recurring ones.
	if in.DepartmentID != nil && in.RecurringID == nil && (id == nil || cur.DepartmentID == nil || *cur.DepartmentID != *in.DepartmentID) {
		if err := approvals.CheckDepartment(ctx, q, in.DepartmentID, false); err != nil {
			return View{}, err
		}
	}
	c, err := compute(ctx, q, &in)
	if err != nil {
		return View{}, err
	}
	res := c.calc
	if !res.PPN.IsZero() {
		if err := vat.CheckOpen(ctx, q, in.Date.Time); err != nil {
			return View{}, err
		}
	}
	amountDue := res.AmountDue
	if amountDue.IsNegative() {
		return View{}, httpjson.Invalid(map[string]string{"lines": "negative_total"})
	}
	status, paid := "paid", amountDue
	if in.PayLater {
		status, paid = "unpaid", money.Zero
		if amountDue.IsZero() {
			status = "paid"
		}
	}
	var e sqlc.Expense
	if id == nil {
		number, err := numbering.Next(ctx, q, b.ID, "expense", in.Date.Time)
		if err != nil {
			return View{}, err
		}
		var createdBy *uuid.UUID
		if b.UserID != uuid.Nil {
			createdBy = &b.UserID
		}
		e, err = qs.InsertExpense(ctx, sqlc.InsertExpenseParams{
			BusinessID: b.ID, Number: number, Date: in.Date.Time, ContactID: in.ContactID, PayLater: in.PayLater,
			PayFromAccountID: in.PayFromAccountID, PaymentMethod: in.PaymentMethod, DueDate: c.dueDate, PaymentTermsDays: c.terms,
			PricesIncludeTax: in.PricesIncludeTax, TransactionCode: in.TransactionCode, Memo: strings.TrimSpace(in.Memo),
			Subtotal: res.Subtotal, Dpp: res.DPP, Ppn: res.PPN, Total: res.Total, Withholding: res.Withholding,
			AmountDue: amountDue, AmountPaid: paid, Status: status, RecurringID: in.RecurringID, CreatedBy: createdBy,
			DepartmentID: in.DepartmentID,
		})
		if err != nil {
			return View{}, err
		}
	} else {
		e, err = qs.UpdateExpense(ctx, sqlc.UpdateExpenseParams{
			BusinessID: b.ID, ID: *id, Date: in.Date.Time, ContactID: in.ContactID, PayLater: in.PayLater,
			PayFromAccountID: in.PayFromAccountID, PaymentMethod: in.PaymentMethod, DueDate: c.dueDate, PaymentTermsDays: c.terms,
			PricesIncludeTax: in.PricesIncludeTax, TransactionCode: in.TransactionCode, Memo: strings.TrimSpace(in.Memo),
			Subtotal: res.Subtotal, Dpp: res.DPP, Ppn: res.PPN, Total: res.Total, Withholding: res.Withholding,
			AmountDue: amountDue, AmountPaid: paid, Status: status, DepartmentID: in.DepartmentID,
		})
		if err != nil {
			return View{}, err
		}
		if err := qs.DeleteExpenseLines(ctx, sqlc.DeleteExpenseLinesParams{BusinessID: b.ID, ExpenseID: e.ID}); err != nil {
			return View{}, err
		}
		if err := qs.DeleteExpenseWithholdings(ctx, sqlc.DeleteExpenseWithholdingsParams{BusinessID: b.ID, ExpenseID: e.ID}); err != nil {
			return View{}, err
		}
	}
	for _, l := range c.lines {
		l.ExpenseID = e.ID
		if _, err := qs.InsertExpenseLine(ctx, l); err != nil {
			return View{}, err
		}
	}
	for _, w := range c.withholdings {
		w.ExpenseID = e.ID
		if _, err := qs.InsertExpenseWithholding(ctx, w); err != nil {
			return View{}, err
		}
	}
	lines := c.entryLines
	if in.PayLater {
		ap, err := apAccount(ctx, q, c.contact)
		if err != nil {
			return View{}, err
		}
		lines = append(lines, ledger.Cr(ap, amountDue, e.Number).WithContact(in.ContactID))
	} else {
		lines = append(lines, ledger.Cr(*in.PayFromAccountID, amountDue, e.Number).WithContact(in.ContactID))
	}
	if _, err := ledger.Repost(ctx, q, ledger.Entry{Date: e.Date, SourceType: SourceExpense, SourceID: &e.ID,
		SourceNumber: e.Number, Memo: e.Memo, Lines: lines}); err != nil {
		return View{}, err
	}
	if len(in.AttachmentIDs) > 0 {
		if _, err := q.Exec(ctx, `UPDATE attachments SET entity_id = $3
			WHERE business_id = $1 AND id = ANY($2) AND entity = 'expense' AND (entity_id IS NULL OR entity_id = $3)`, b.ID, in.AttachmentIDs, e.ID); err != nil {
			return View{}, err
		}
	}
	action := "create"
	if id != nil {
		action = "update"
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: action, Entity: "expense", EntityID: e.ID,
		Summary: fmt.Sprintf("%s Rp%s", e.Number, e.Total.StringFixed(0))}); err != nil {
		return View{}, err
	}
	v, err := Get(ctx, q, e.ID)
	v.Taxes = res.Taxes
	return v, err
}

// Void reverses an expense. Its payments must be voided first.
func Void(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	e, err := qs.GetExpenseForUpdate(ctx, sqlc.GetExpenseForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if e.Status == "void" {
		return httpjson.Conflict("expense_void", "this expense is already void")
	}
	if err := tenancy.CheckLockDate(ctx, e.Date); err != nil {
		return err
	}
	paid, err := qs.SumLiveExpensePayments(ctx, sqlc.SumLiveExpensePaymentsParams{BusinessID: b.ID, ExpenseID: id})
	if err != nil {
		return err
	}
	if paid.IsPositive() {
		return httpjson.Conflict("has_payments", "void the payments of this expense first")
	}
	if err := ledger.ReverseSource(ctx, q, SourceExpense, id); err != nil {
		return err
	}
	if err := qs.VoidExpense(ctx, sqlc.VoidExpenseParams{BusinessID: b.ID, ID: id}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "expense", EntityID: id, Summary: e.Number})
}

// PaymentInput pays a pay-later expense.
type PaymentInput struct {
	Date      datex.Date      `json:"date"`
	AccountID uuid.UUID       `json:"account_id"`
	Amount    decimal.Decimal `json:"amount"` // zero = the outstanding amount
	Memo      string          `json:"memo"`
}

func statusFor(due, paid money.D) string {
	switch {
	case paid.GreaterThanOrEqual(due):
		return "paid"
	case paid.IsPositive():
		return "partial"
	}
	return "unpaid"
}

// Pay records a payment of a pay-later expense: Dr AP (contact) / Cr account.
func Pay(ctx context.Context, q dbx.Querier, expenseID uuid.UUID, in PaymentInput) (sqlc.ExpensePayment, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	var p sqlc.ExpensePayment
	if in.Date.IsZero() {
		return p, httpjson.Invalid(map[string]string{"date": "required"})
	}
	if err := tenancy.CheckLockDate(ctx, in.Date.Time); err != nil {
		return p, err
	}
	e, err := qs.GetExpenseForUpdate(ctx, sqlc.GetExpenseForUpdateParams{BusinessID: b.ID, ID: expenseID})
	if err != nil {
		return p, httpjson.ErrNotFound
	}
	if !e.PayLater {
		return p, httpjson.Conflict("not_pay_later", "this expense was paid when it was recorded")
	}
	if e.Status == "void" {
		return p, httpjson.Conflict("expense_void", "this expense is void")
	}
	if in.Date.Before(e.Date) {
		return p, httpjson.Invalid(map[string]string{"date": "before_expense_date"})
	}
	if _, err := checkAccount(ctx, q, in.AccountID, "account_id", "cash_bank", "credit_card"); err != nil {
		return p, err
	}
	open := e.AmountDue.Sub(e.AmountPaid)
	amt := money.Round2(in.Amount)
	if amt.IsZero() {
		amt = open
	}
	if !amt.IsPositive() {
		return p, httpjson.Invalid(map[string]string{"amount": "must_be_positive"})
	}
	if amt.GreaterThan(open) {
		return p, httpjson.Invalid(map[string]string{"amount": "exceeds_outstanding"})
	}
	var contact *sqlc.Contact
	if e.ContactID != nil {
		ct, err := contacts.Get(ctx, q, b.ID, *e.ContactID)
		if err != nil {
			return p, err
		}
		contact = &ct
	}
	ap, err := apAccount(ctx, q, contact)
	if err != nil {
		return p, err
	}
	number, err := numbering.Next(ctx, q, b.ID, "expense_payment", in.Date.Time)
	if err != nil {
		return p, err
	}
	p, err = qs.InsertExpensePayment(ctx, sqlc.InsertExpensePaymentParams{BusinessID: b.ID, Number: number, ExpenseID: e.ID,
		Date: in.Date.Time, AccountID: in.AccountID, Amount: amt, Memo: strings.TrimSpace(in.Memo)})
	if err != nil {
		return p, err
	}
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: p.Date, SourceType: SourcePayment, SourceID: &p.ID, SourceNumber: p.Number,
		Memo: "Pembayaran " + e.Number, Lines: []ledger.Line{
			ledger.Dr(ap, amt, e.Number).WithContact(e.ContactID),
			ledger.Cr(in.AccountID, amt, e.Number).WithContact(e.ContactID),
		}}); err != nil {
		return p, err
	}
	paid := e.AmountPaid.Add(amt)
	if err := qs.SetExpensePaid(ctx, sqlc.SetExpensePaidParams{BusinessID: b.ID, ID: e.ID, AmountPaid: paid, Status: statusFor(e.AmountDue, paid)}); err != nil {
		return p, err
	}
	return p, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "expense_payment", EntityID: p.ID,
		Summary: fmt.Sprintf("%s untuk %s Rp%s", p.Number, e.Number, amt.StringFixed(0))})
}

// VoidPayment reverses an expense payment.
func VoidPayment(ctx context.Context, q dbx.Querier, paymentID uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	p, err := qs.GetExpensePayment(ctx, sqlc.GetExpensePaymentParams{BusinessID: b.ID, ID: paymentID})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if p.VoidedAt != nil {
		return httpjson.Conflict("payment_void", "this payment is already void")
	}
	if err := tenancy.CheckLockDate(ctx, p.Date); err != nil {
		return err
	}
	e, err := qs.GetExpenseForUpdate(ctx, sqlc.GetExpenseForUpdateParams{BusinessID: b.ID, ID: p.ExpenseID})
	if err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourcePayment, p.ID); err != nil {
		return err
	}
	if err := qs.VoidExpensePayment(ctx, sqlc.VoidExpensePaymentParams{BusinessID: b.ID, ID: p.ID}); err != nil {
		return err
	}
	paid := e.AmountPaid.Sub(p.Amount)
	if err := qs.SetExpensePaid(ctx, sqlc.SetExpensePaidParams{BusinessID: b.ID, ID: e.ID, AmountPaid: paid, Status: statusFor(e.AmountDue, paid)}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "expense_payment", EntityID: p.ID, Summary: p.Number})
}

// SetSlip records the withholding slip number and date for a withholding row.
func SetSlip(ctx context.Context, q dbx.Querier, withholdingID uuid.UUID, number string, date datex.Date) (sqlc.ExpenseWithholding, error) {
	b := tenancy.From(ctx)
	w, err := sqlc.New(q).SetWithholdingSlip(ctx, sqlc.SetWithholdingSlipParams{BusinessID: b.ID, ID: withholdingID,
		SlipNumber: strings.TrimSpace(number), SlipDate: date.Ptr()})
	if err != nil {
		if dbx.IsNoRows(err) {
			return w, httpjson.ErrNotFound
		}
		return w, err
	}
	return w, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "expense_withholding", EntityID: w.ID, Summary: "Bukti potong " + w.SlipNumber})
}

// ListFilter filters List.
type ListFilter struct {
	From, To  *time.Time
	Status    string
	ContactID *uuid.UUID
	Query     string
	Limit     int
	Offset    int
}

// ListRow is an expense in a list.
type ListRow struct {
	ID          uuid.UUID       `json:"id"`
	Number      string          `json:"number"`
	Date        time.Time       `json:"date"`
	ContactID   *uuid.UUID      `json:"contact_id"`
	ContactName string          `json:"contact_name"`
	Category    string          `json:"category"` // first line's account name
	Memo        string          `json:"memo"`
	Status      string          `json:"status"`
	DueDate     *time.Time      `json:"due_date"`
	Total       decimal.Decimal `json:"total"`
	AmountDue   decimal.Decimal `json:"amount_due"`
	BalanceDue  decimal.Decimal `json:"balance_due"`
}

// List lists expenses of the business in ctx, newest first.
func List(ctx context.Context, q dbx.Querier, f ListFilter) ([]ListRow, error) {
	b := tenancy.From(ctx)
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	var like *string
	if s := strings.TrimSpace(f.Query); s != "" {
		v := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
		like = &v
	}
	var status *string
	if f.Status != "" {
		status = &f.Status
	}
	rows, err := q.Query(ctx, `
		SELECT e.id, e.number, e.date, e.contact_id, COALESCE(c.name, ''),
		       COALESCE((SELECT a.name FROM expense_lines l JOIN accounts a ON a.id = l.account_id
		                 WHERE l.expense_id = e.id ORDER BY l.line_no LIMIT 1), ''),
		       e.memo, e.status, e.due_date, e.total, e.amount_due,
		       CASE WHEN e.status = 'void' THEN 0 ELSE e.amount_due - e.amount_paid END
		FROM expenses e LEFT JOIN contacts c ON c.id = e.contact_id
		WHERE e.business_id = $1
		  AND ($2::date IS NULL OR e.date >= $2) AND ($3::date IS NULL OR e.date <= $3)
		  AND ($4::text IS NULL OR e.status = $4 OR ($4 = 'open' AND e.status IN ('unpaid','partial')))
		  AND ($5::uuid IS NULL OR e.contact_id = $5)
		  AND ($6::text IS NULL OR e.number ILIKE $6 OR e.memo ILIKE $6 OR c.name ILIKE $6)
		ORDER BY e.date DESC, e.number DESC
		LIMIT $7 OFFSET $8`, b.ID, f.From, f.To, status, f.ContactID, like, f.Limit, max(f.Offset, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ListRow{}
	for rows.Next() {
		var r ListRow
		if err := rows.Scan(&r.ID, &r.Number, &r.Date, &r.ContactID, &r.ContactName, &r.Category, &r.Memo, &r.Status,
			&r.DueDate, &r.Total, &r.AmountDue, &r.BalanceDue); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
