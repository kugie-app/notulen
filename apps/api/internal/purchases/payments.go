package purchases

import (
	"context"
	"strconv"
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

// Payment methods.
var paymentMethods = map[string]bool{"cash": true, "bank_transfer": true, "giro": true, "cheque": true, "credit_card": true, "other": true}

// IsGiro reports whether a method posts to giro_payable until cleared.
func IsGiro(method string) bool { return method == "giro" || method == "cheque" }

// Allocation is the part of a payment that settles one bill. Discount is a
// payment discount taken on that bill (credited to purchase_discount).
// Withholdings is PPh withheld at payment time: it settles the bill too, but
// is owed to the tax office. A request gives tax_id and optionally base (the
// bill's DPP not withheld on yet by default) and the slip; the rest,
// including Withheld (their total), is calculated.
type Allocation struct {
	BillID       uuid.UUID     `json:"bill_id"`
	BillNumber   string        `json:"bill_number"`
	Amount       money.D       `json:"amount"`
	Discount     money.D       `json:"discount"`
	Withheld     money.D       `json:"withheld"`
	Withholdings []Withholding `json:"withholdings"`
}

// Payment pays one supplier's bills from a cash or bank account. Amount is
// what leaves the account for the supplier (bank charges are extra); any
// part not allocated to bills becomes a supplier down payment.
type Payment struct {
	ID              uuid.UUID    `json:"id"`
	Number          string       `json:"number"`
	Date            datex.Date   `json:"date"`
	SupplierID      uuid.UUID    `json:"supplier_id"`
	SupplierName    string       `json:"supplier_name"`
	AccountID       uuid.UUID    `json:"account_id"`
	Method          string       `json:"method"`
	GiroNumber      string       `json:"giro_number"`
	GiroDueDate     datex.Date   `json:"giro_due_date"`
	GiroClearedDate datex.Date   `json:"giro_cleared_date"`
	Amount          money.D      `json:"amount"`
	BankCharges     money.D      `json:"bank_charges"`
	Allocated       money.D      `json:"allocated"`
	Discount        money.D      `json:"discount"`
	Withheld        money.D      `json:"withheld"`
	Overpayment     money.D      `json:"overpayment"`
	DepositID       *uuid.UUID   `json:"deposit_id"`
	Reference       string       `json:"reference"`
	Memo            string       `json:"memo"`
	Status          string       `json:"status"`
	Allocations     []Allocation `json:"allocations"`
}

// depositOfPayment returns the down payment created by a payment's
// overpayment, if any, with what has been applied of it.
func depositOfPayment(ctx context.Context, q dbx.Querier, col string, id uuid.UUID) (*uuid.UUID, money.D, error) {
	var dep uuid.UUID
	var applied money.D
	err := q.QueryRow(ctx, `SELECT id, applied FROM purchase_deposits WHERE `+col+` = $1 AND status <> 'void'`, id).Scan(&dep, &applied)
	if dbx.IsNoRows(err) {
		return nil, money.Zero, nil
	}
	return &dep, applied, err
}

// SavePayment creates (p.ID == Nil) or replaces a payment.
func SavePayment(ctx context.Context, q dbx.Querier, p *Payment) error {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if p.Date.IsZero() {
		f["date"] = "required"
	}
	if p.Method == "" {
		p.Method = "bank_transfer"
	}
	if !paymentMethods[p.Method] {
		f["method"] = "invalid"
	}
	if IsGiro(p.Method) && p.GiroNumber == "" {
		f["giro_number"] = "required"
	}
	if p.Amount.IsNegative() {
		f["amount"] = "negative"
	}
	if p.BankCharges.IsNegative() {
		f["bank_charges"] = "negative"
	}
	for i, a := range p.Allocations {
		if a.Amount.IsNegative() || a.Discount.IsNegative() || (a.Amount.Add(a.Discount).IsZero() && len(a.Withholdings) == 0) {
			f["allocations."+itoa(i)+".amount"] = "must_be_positive"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, p.Date.Time); err != nil {
		return err
	}
	sup, err := supplier(ctx, q, p.SupplierID)
	if err != nil {
		return err
	}
	p.SupplierName = sup.Name
	if err := cashAccount(ctx, q, p.AccountID); err != nil {
		return err
	}
	touched := map[uuid.UUID]bool{}
	slips := map[withheldKey]Withholding{}
	action := "create"
	if p.ID == uuid.Nil {
		if p.Number, err = numbering.Next(ctx, q, b.ID, SourcePayment, p.Date.Time); err != nil {
			return err
		}
		if err := q.QueryRow(ctx, `INSERT INTO purchase_payments (business_id, number, date, supplier_id, account_id, amount) VALUES ($1,$2,$3,$4,$5,0) RETURNING id`,
			b.ID, p.Number, p.Date.Time, p.SupplierID, p.AccountID).Scan(&p.ID); err != nil {
			return err
		}
	} else {
		action = "update"
		var status string
		var oldDate time.Time
		var cleared *time.Time
		if err := q.QueryRow(ctx, `SELECT number, status, date, giro_cleared_date FROM purchase_payments WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, p.ID).
			Scan(&p.Number, &status, &oldDate, &cleared); err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if status == "void" {
			return errVoid
		}
		if err := tenancy.CheckLockDate(ctx, oldDate); err != nil {
			return err
		}
		if cleared != nil {
			return httpjson.Conflict("giro_cleared", "this giro has been cleared; undo the clearing first")
		}
		if err := dropPaymentDeposit(ctx, q, p.ID); err != nil {
			return err
		}
		if slips, err = dropPaymentWithholdings(ctx, q, p.ID); err != nil {
			return err
		}
		rows, err := q.Query(ctx, `DELETE FROM purchase_payment_allocations WHERE payment_id = $1 RETURNING bill_id`, p.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			touched[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	p.Allocated, p.Discount, p.Withheld = money.Zero, money.Zero, money.Zero
	var pph []ledger.Line
	for i := range p.Allocations {
		a := &p.Allocations[i]
		a.Amount, a.Discount = money.Round2(a.Amount), money.Round2(a.Discount)
		var bsup uuid.UUID
		var status string
		if err := q.QueryRow(ctx, `SELECT supplier_id, status, number FROM purchase_bills WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, a.BillID).
			Scan(&bsup, &status, &a.BillNumber); err != nil {
			return httpjson.Invalid(map[string]string{"allocations." + itoa(i) + ".bill_id": "not_found"})
		}
		if bsup != p.SupplierID {
			return httpjson.Invalid(map[string]string{"allocations." + itoa(i) + ".bill_id": "other_supplier"})
		}
		if status == "void" {
			return httpjson.Invalid(map[string]string{"allocations." + itoa(i) + ".bill_id": "bill_void"})
		}
		lines, err := withholdOnPayment(ctx, q, p, i, slips)
		if err != nil {
			return err
		}
		pph = append(pph, lines...)
		if _, err := q.Exec(ctx, `INSERT INTO purchase_payment_allocations (payment_id, business_id, bill_id, amount, discount, withheld) VALUES ($1,$2,$3,$4,$5,$6)`,
			p.ID, b.ID, a.BillID, a.Amount, a.Discount, a.Withheld); err != nil {
			return err
		}
		p.Withheld = p.Withheld.Add(a.Withheld)
		touched[a.BillID] = true
		p.Allocated = p.Allocated.Add(a.Amount)
		p.Discount = p.Discount.Add(a.Discount)
	}
	p.Amount = money.Round2(p.Amount)
	p.Overpayment = p.Amount.Sub(p.Allocated)
	if p.Overpayment.IsNegative() {
		return httpjson.Invalid(map[string]string{"amount": "less_than_allocated"})
	}
	if p.Amount.IsZero() && p.Discount.IsZero() && p.Withheld.IsZero() {
		return httpjson.Invalid(map[string]string{"amount": "required"})
	}
	if _, err := q.Exec(ctx, `
		UPDATE purchase_payments SET date=$3, supplier_id=$4, account_id=$5, method=$6, giro_number=$7, giro_due_date=$8, amount=$9,
			bank_charges=$10, allocated=$11, discount=$12, overpayment=$13, reference=$14, memo=$15, withheld=$16, status='posted', updated_at=now()
		WHERE business_id=$1 AND id=$2`, b.ID, p.ID, p.Date.Time, p.SupplierID, p.AccountID, p.Method, p.GiroNumber, p.GiroDueDate.Ptr(),
		p.Amount, p.BankCharges, p.Allocated, p.Discount, p.Overpayment, p.Reference, p.Memo, p.Withheld); err != nil {
		return err
	}
	for id := range touched {
		if err := refreshBill(ctx, q, id); err != nil {
			return err
		}
	}

	desc := "Pembayaran " + p.Number + " - " + sup.Name
	keys := []string{"purchase_discount"}
	if IsGiro(p.Method) {
		keys = append(keys, "giro_payable")
	}
	if p.BankCharges.IsPositive() {
		keys = append(keys, "bank_charges")
	}
	if p.Overpayment.IsPositive() {
		keys = append(keys, "purchase_deposit")
	}
	m, err := ledger.Mappings(ctx, q, keys...)
	if err != nil {
		return err
	}
	ap, err := apAccount(ctx, q, sup)
	if err != nil {
		return err
	}
	credit := p.AccountID
	if IsGiro(p.Method) {
		credit = m["giro_payable"]
	}
	lines := []ledger.Line{
		ledger.Dr(ap, p.Allocated.Add(p.Discount).Add(p.Withheld), desc).WithContact(&p.SupplierID),
		ledger.Cr(m["purchase_discount"], p.Discount, desc+" (potongan)"),
		ledger.Cr(credit, p.Amount, desc),
	}
	lines = append(lines, pph...)
	p.DepositID = nil
	if p.Overpayment.IsPositive() {
		lines = append(lines, ledger.Dr(m["purchase_deposit"], p.Overpayment, desc+" (lebih bayar)").WithContact(&p.SupplierID))
		number, err := numbering.Next(ctx, q, b.ID, SourceDeposit, p.Date.Time)
		if err != nil {
			return err
		}
		var dep uuid.UUID
		if err := q.QueryRow(ctx, `INSERT INTO purchase_deposits (business_id, number, date, supplier_id, account_id, payment_id, amount, memo)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, b.ID, number, p.Date.Time, p.SupplierID, p.AccountID, p.ID, p.Overpayment,
			"Lebih bayar "+p.Number).Scan(&dep); err != nil {
			return err
		}
		p.DepositID = &dep
	}
	if p.BankCharges.IsPositive() {
		lines = append(lines, ledger.Dr(m["bank_charges"], p.BankCharges, desc+" (biaya bank)"), ledger.Cr(p.AccountID, p.BankCharges, desc+" (biaya bank)"))
	}
	if _, err := ledger.Repost(ctx, q, ledger.Entry{Date: p.Date.Time, SourceType: SourcePayment, SourceID: &p.ID, SourceNumber: p.Number,
		Memo: desc, Lines: lines}); err != nil {
		return err
	}
	p.Status = "posted"
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: SourcePayment, EntityID: p.ID, Summary: p.Number + " Rp" + p.Amount.StringFixed(0)})
}

// dropPaymentDeposit voids the down payment created by a payment's
// overpayment; it refuses if any of it has been applied.
func dropPaymentDeposit(ctx context.Context, q dbx.Querier, paymentID uuid.UUID) error {
	dep, applied, err := depositOfPayment(ctx, q, "payment_id", paymentID)
	if err != nil || dep == nil {
		return err
	}
	if applied.IsPositive() {
		return httpjson.Conflict("deposit_applied", "the overpayment of this payment has been applied to bills; remove those applications first")
	}
	_, err = q.Exec(ctx, `UPDATE purchase_deposits SET status = 'void', updated_at = now() WHERE id = $1`, *dep)
	return err
}

// VoidPayment reverses a payment (and its giro clearing) and reopens its bills.
func VoidPayment(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number, status string
	var date time.Time
	var cleared *time.Time
	if err := q.QueryRow(ctx, `SELECT number, status, date, giro_cleared_date FROM purchase_payments WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).
		Scan(&number, &status, &date, &cleared); err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if status == "void" {
		return errVoid
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if cleared != nil {
		if err := tenancy.CheckLockDate(ctx, *cleared); err != nil {
			return err
		}
	}
	if err := dropPaymentDeposit(ctx, q, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceGiroClearing, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourcePayment, id); err != nil {
		return err
	}
	if _, err := dropPaymentWithholdings(ctx, q, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_payments SET status = 'void', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT bill_id FROM purchase_payment_allocations WHERE payment_id = $1`, id)
	if err != nil {
		return err
	}
	var bills []uuid.UUID
	for rows.Next() {
		var bid uuid.UUID
		if err := rows.Scan(&bid); err != nil {
			rows.Close()
			return err
		}
		bills = append(bills, bid)
	}
	rows.Close()
	for _, bid := range bills {
		if err := refreshBill(ctx, q, bid); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: SourcePayment, EntityID: id, Summary: number})
}

// ClearGiro records that a giro or cheque was cashed by the bank on date:
// Dr giro_payable / Cr the payment's bank account. With undo it reverses
// the clearing.
func ClearGiro(ctx context.Context, q dbx.Querier, id uuid.UUID, date time.Time, undo bool) error {
	b := tenancy.From(ctx)
	var number, status, method string
	var payDate time.Time
	var cleared *time.Time
	var account, supplierID uuid.UUID
	var amount money.D
	if err := q.QueryRow(ctx, `SELECT number, status, method, date, giro_cleared_date, account_id, supplier_id, amount FROM purchase_payments
		WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).Scan(&number, &status, &method, &payDate, &cleared, &account, &supplierID, &amount); err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	if status == "void" {
		return errVoid
	}
	if !IsGiro(method) {
		return httpjson.Conflict("not_giro", "this payment is not a giro or cheque")
	}
	if undo {
		if cleared == nil {
			return httpjson.Conflict("giro_not_cleared", "this giro has not been cleared")
		}
		if err := tenancy.CheckLockDate(ctx, *cleared); err != nil {
			return err
		}
		if err := ledger.ReverseSource(ctx, q, SourceGiroClearing, id); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE purchase_payments SET giro_cleared_date = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: SourcePayment, EntityID: id, Summary: number + " giro clearing undone"})
	}
	if cleared != nil {
		return httpjson.Conflict("giro_cleared", "this giro is already cleared")
	}
	if date.IsZero() {
		return httpjson.Invalid(map[string]string{"date": "required"})
	}
	if date.Before(payDate) {
		return httpjson.Invalid(map[string]string{"date": "before_payment"})
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	giro, err := ledger.Mapped(ctx, q, "giro_payable")
	if err != nil {
		return err
	}
	desc := "Pencairan giro " + number
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: date, SourceType: SourceGiroClearing, SourceID: &id, SourceNumber: number, Memo: desc,
		Lines: []ledger.Line{ledger.Dr(giro, amount, desc), ledger.Cr(account, amount, desc)}}); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_payments SET giro_cleared_date = $2, updated_at = now() WHERE id = $1`, id, date); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: SourcePayment, EntityID: id, Summary: number + " giro cleared"})
}

// GetPayment loads a payment with its allocations.
func GetPayment(ctx context.Context, q dbx.Querier, id uuid.UUID) (Payment, error) {
	p := Payment{ID: id, Allocations: []Allocation{}}
	var due, cleared *time.Time
	err := q.QueryRow(ctx, `
		SELECT p.number, p.date, p.supplier_id, c.name, p.account_id, p.method, p.giro_number, p.giro_due_date, p.giro_cleared_date, p.amount,
			p.bank_charges, p.allocated, p.discount, p.withheld, p.overpayment, p.reference, p.memo, p.status
		FROM purchase_payments p JOIN contacts c ON c.id = p.supplier_id WHERE p.business_id = $1 AND p.id = $2`, tenancy.From(ctx).ID, id).
		Scan(&p.Number, &p.Date.Time, &p.SupplierID, &p.SupplierName, &p.AccountID, &p.Method, &p.GiroNumber, &due, &cleared, &p.Amount,
			&p.BankCharges, &p.Allocated, &p.Discount, &p.Withheld, &p.Overpayment, &p.Reference, &p.Memo, &p.Status)
	if dbx.IsNoRows(err) {
		return p, httpjson.ErrNotFound
	}
	if err != nil {
		return p, err
	}
	if due != nil {
		p.GiroDueDate = datex.Of(*due)
	}
	if cleared != nil {
		p.GiroClearedDate = datex.Of(*cleared)
	}
	if p.DepositID, _, err = depositOfPayment(ctx, q, "payment_id", id); err != nil {
		return p, err
	}
	ws, err := listWithholdings(ctx, q, `w.payment_id = $2`, id)
	if err != nil {
		return p, err
	}
	rows, err := q.Query(ctx, `SELECT a.bill_id, b.number, a.amount, a.discount, a.withheld FROM purchase_payment_allocations a JOIN purchase_bills b ON b.id = a.bill_id
		WHERE a.payment_id = $1 ORDER BY b.date, b.number`, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		a := Allocation{Withholdings: []Withholding{}}
		if err := rows.Scan(&a.BillID, &a.BillNumber, &a.Amount, &a.Discount, &a.Withheld); err != nil {
			return p, err
		}
		for _, w := range ws {
			if w.BillID == a.BillID {
				a.Withholdings = append(a.Withholdings, w.Withholding)
			}
		}
		p.Allocations = append(p.Allocations, a)
	}
	return p, rows.Err()
}

func itoa(i int) string { return strconv.Itoa(i) }
