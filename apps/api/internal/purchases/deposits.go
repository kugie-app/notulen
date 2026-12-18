package purchases

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// DepositApplication applies part of a down payment to a bill.
type DepositApplication struct {
	ID         uuid.UUID  `json:"id"`
	DepositID  uuid.UUID  `json:"deposit_id"`
	BillID     uuid.UUID  `json:"bill_id"`
	BillNumber string     `json:"bill_number"`
	Date       datex.Date `json:"date"`
	Amount     money.D    `json:"amount"`
}

// Deposit is a supplier down payment (uang muka pembelian), or a supplier
// credit left by an overpayment (PaymentID) or a return (ReturnID).
type Deposit struct {
	ID           uuid.UUID            `json:"id"`
	Number       string               `json:"number"`
	Date         datex.Date           `json:"date"`
	SupplierID   uuid.UUID            `json:"supplier_id"`
	SupplierName string               `json:"supplier_name"`
	AccountID    *uuid.UUID           `json:"account_id"`
	PaymentID    *uuid.UUID           `json:"payment_id"`
	ReturnID     *uuid.UUID           `json:"return_id"`
	Amount       money.D              `json:"amount"`
	Applied      money.D              `json:"applied"`
	Remaining    money.D              `json:"remaining"`
	Reference    string               `json:"reference"`
	Memo         string               `json:"memo"`
	Status       string               `json:"status"`
	Applications []DepositApplication `json:"applications"`
}

// CreateDeposit records a down payment paid to a supplier:
// Dr purchase_deposit / Cr the cash or bank account.
func CreateDeposit(ctx context.Context, q dbx.Querier, d *Deposit) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if d.Date.IsZero() {
		f["date"] = "required"
	}
	if !d.Amount.IsPositive() {
		f["amount"] = "must_be_positive"
	}
	if d.AccountID == nil {
		f["account_id"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, d.Date.Time); err != nil {
		return err
	}
	sup, err := supplier(ctx, q, d.SupplierID)
	if err != nil {
		return err
	}
	d.SupplierName = sup.Name
	if err := cashAccount(ctx, q, *d.AccountID); err != nil {
		return err
	}
	dep, err := ledger.Mapped(ctx, q, "purchase_deposit")
	if err != nil {
		return err
	}
	d.Amount = money.Round2(d.Amount)
	if d.Number, err = numbering.Next(ctx, q, b.ID, SourceDeposit, d.Date.Time); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `INSERT INTO purchase_deposits (business_id, number, date, supplier_id, account_id, amount, reference, memo)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, b.ID, d.Number, d.Date.Time, d.SupplierID, d.AccountID, d.Amount, d.Reference, d.Memo).Scan(&d.ID); err != nil {
		return err
	}
	desc := "Uang muka pembelian " + d.Number + " - " + sup.Name
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: d.Date.Time, SourceType: SourceDeposit, SourceID: &d.ID, SourceNumber: d.Number, Memo: desc,
		Lines: []ledger.Line{ledger.Dr(dep, d.Amount, desc).WithContact(&d.SupplierID), ledger.Cr(*d.AccountID, d.Amount, desc)}}); err != nil {
		return err
	}
	d.Status, d.Applied, d.Remaining = "open", money.Zero, d.Amount
	return audit.Record(ctx, q, audit.Entry{Action: "create", Entity: SourceDeposit, EntityID: d.ID, Summary: d.Number + " Rp" + d.Amount.StringFixed(0)})
}

func refreshDeposit(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	var remaining money.D
	err := q.QueryRow(ctx, `
		UPDATE purchase_deposits d SET applied = s.applied,
			status = CASE WHEN d.status = 'void' THEN 'void' WHEN d.amount - s.applied <= 0 THEN 'applied' ELSE 'open' END, updated_at = now()
		FROM (SELECT COALESCE(sum(amount), 0) AS applied FROM purchase_deposit_applications WHERE deposit_id = $1) s
		WHERE d.id = $1 RETURNING d.amount - d.applied`, id).Scan(&remaining)
	if err != nil {
		return err
	}
	if remaining.IsNegative() {
		return httpjson.Invalid(map[string]string{"amount": "exceeds_deposit"})
	}
	return nil
}

// ApplyDeposit applies amount of a down payment to a bill of the same
// supplier: Dr AP / Cr purchase_deposit.
func ApplyDeposit(ctx context.Context, q dbx.Querier, depositID, billID uuid.UUID, date time.Time, amount money.D) (DepositApplication, error) {
	b := tenancy.From(ctx)
	app := DepositApplication{DepositID: depositID, BillID: billID, Date: datex.Of(date), Amount: money.Round2(amount)}
	if date.IsZero() {
		return app, httpjson.Invalid(map[string]string{"date": "required"})
	}
	if !app.Amount.IsPositive() {
		return app, httpjson.Invalid(map[string]string{"amount": "must_be_positive"})
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return app, err
	}
	var dsup uuid.UUID
	var dstatus, dnumber string
	var ddate time.Time
	if err := q.QueryRow(ctx, `SELECT supplier_id, status, number, date FROM purchase_deposits WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, depositID).
		Scan(&dsup, &dstatus, &dnumber, &ddate); err != nil {
		return app, httpjson.ErrNotFound
	}
	if dstatus == "void" {
		return app, errVoid
	}
	if date.Before(ddate) {
		return app, httpjson.Invalid(map[string]string{"date": "before_deposit"})
	}
	var bsup uuid.UUID
	var bstatus string
	if err := q.QueryRow(ctx, `SELECT supplier_id, status, number FROM purchase_bills WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, billID).
		Scan(&bsup, &bstatus, &app.BillNumber); err != nil {
		return app, errNotOpen("bill_id")
	}
	if bsup != dsup {
		return app, httpjson.Invalid(map[string]string{"bill_id": "other_supplier"})
	}
	if bstatus == "void" {
		return app, httpjson.Invalid(map[string]string{"bill_id": "bill_void"})
	}
	if err := q.QueryRow(ctx, `INSERT INTO purchase_deposit_applications (business_id, deposit_id, bill_id, date, amount) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		b.ID, depositID, billID, date, app.Amount).Scan(&app.ID); err != nil {
		return app, err
	}
	if err := refreshDeposit(ctx, q, depositID); err != nil {
		return app, err
	}
	if err := refreshBill(ctx, q, billID); err != nil {
		return app, err
	}
	sup, err := supplier(ctx, q, dsup)
	if err != nil {
		return app, err
	}
	ap, err := apAccount(ctx, q, sup)
	if err != nil {
		return app, err
	}
	dep, err := ledger.Mapped(ctx, q, "purchase_deposit")
	if err != nil {
		return app, err
	}
	desc := "Pemakaian uang muka " + dnumber + " untuk " + app.BillNumber
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: date, SourceType: SourceDepositApplication, SourceID: &app.ID, SourceNumber: dnumber, Memo: desc,
		Lines: []ledger.Line{ledger.Dr(ap, app.Amount, desc).WithContact(&dsup), ledger.Cr(dep, app.Amount, desc).WithContact(&dsup)}}); err != nil {
		return app, err
	}
	return app, audit.Record(ctx, q, audit.Entry{Action: "apply", Entity: SourceDeposit, EntityID: depositID, Summary: desc + " Rp" + app.Amount.StringFixed(0)})
}

// RemoveDepositApplication reverses an application.
func RemoveDepositApplication(ctx context.Context, q dbx.Querier, appID uuid.UUID) error {
	b := tenancy.From(ctx)
	var depID, billID uuid.UUID
	var date time.Time
	if err := q.QueryRow(ctx, `SELECT deposit_id, bill_id, date FROM purchase_deposit_applications WHERE business_id = $1 AND id = $2`, b.ID, appID).
		Scan(&depID, &billID, &date); err != nil {
		return httpjson.ErrNotFound
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceDepositApplication, appID); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `DELETE FROM purchase_deposit_applications WHERE id = $1`, appID); err != nil {
		return err
	}
	if err := refreshDeposit(ctx, q, depID); err != nil {
		return err
	}
	if err := refreshBill(ctx, q, billID); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "unapply", Entity: SourceDeposit, EntityID: depID, Summary: "application removed"})
}

// VoidDeposit reverses an unapplied down payment. Credits left by a payment
// or return are voided with that document.
func VoidDeposit(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	var applied money.D
	var paymentID, returnID *uuid.UUID
	if err := q.QueryRow(ctx, `SELECT number, status, date, applied, payment_id, return_id FROM purchase_deposits WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &status, &date, &applied, &paymentID, &returnID); err != nil {
		return httpjson.ErrNotFound
	}
	if status == "void" {
		return errVoid
	}
	if paymentID != nil || returnID != nil {
		return httpjson.Conflict("deposit_from_document", "void the payment or return that created this credit instead")
	}
	if applied.IsPositive() {
		return httpjson.Conflict("deposit_applied", "remove the applications of this down payment first")
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceDeposit, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_deposits SET status = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: SourceDeposit, EntityID: id, Summary: number})
}

// GetDeposit loads a down payment with its applications.
func GetDeposit(ctx context.Context, q dbx.Querier, id uuid.UUID) (Deposit, error) {
	d := Deposit{ID: id, Applications: []DepositApplication{}}
	err := q.QueryRow(ctx, `
		SELECT d.number, d.date, d.supplier_id, c.name, d.account_id, d.payment_id, d.return_id, d.amount, d.applied, d.reference, d.memo, d.status
		FROM purchase_deposits d JOIN contacts c ON c.id = d.supplier_id WHERE d.business_id = $1 AND d.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&d.Number, &d.Date.Time, &d.SupplierID, &d.SupplierName, &d.AccountID, &d.PaymentID, &d.ReturnID, &d.Amount, &d.Applied, &d.Reference, &d.Memo, &d.Status)
	if dbx.IsNoRows(err) {
		return d, httpjson.ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.Remaining = d.Amount.Sub(d.Applied)
	rows, err := q.Query(ctx, `SELECT a.id, a.bill_id, b.number, a.date, a.amount FROM purchase_deposit_applications a JOIN purchase_bills b ON b.id = a.bill_id
		WHERE a.deposit_id = $1 ORDER BY a.date, a.created_at`, id)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		a := DepositApplication{DepositID: id}
		if err := rows.Scan(&a.ID, &a.BillID, &a.BillNumber, &a.Date.Time, &a.Amount); err != nil {
			return d, err
		}
		d.Applications = append(d.Applications, a)
	}
	return d, rows.Err()
}
