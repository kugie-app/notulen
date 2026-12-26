// Package purchaserequests lets employees ask the business to buy something
// (PRO-2026). A request lists what is needed, from whom and why.
//
//	draft -> waiting -> approved: the purchase order is created
//	            |-> returned (fix and send again, same number)
//	            |-> rejected (final)
//
// Nothing is posted: approving only reserves the money in the budget, and the
// journal follows when the goods or the bill arrive (package purchases). The
// request takes a purchase order number when it is first sent, and the order
// keeps it. That order can't be changed to cost more than was approved.
//
// Privacy: a member sees their own requests and those they approve. Seeing
// everyone's needs view on purchases. The tables are not synced to the browser.
package purchaserequests

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/budgets"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/reimbursements"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Source is the entity name of a request.
const Source = "purchase_request"

func init() {
	app.GuardFiles(Source, guardFile)
	approvals.Describe[Source] = func(ctx context.Context, q dbx.Querier, id uuid.UUID) (approvals.Doc, error) {
		h, err := load(ctx, q, id, false)
		return approvals.Doc{Number: h.Number, Title: h.Title, Name: h.UserName, Total: h.Total}, err
	}
}

// Now is the clock; tests replace it.
var Now = time.Now

var wib = time.FixedZone("WIB", 7*3600)

func today() time.Time { return datex.Of(Now().In(wib)).Time }

// newSupplierCode is the PPN transaction code of a supplier without a contact.
const newSupplierCode = "04"

// Input creates or replaces a draft. Drafts may be incomplete.
type Input struct {
	SupplierID   *uuid.UUID `json:"supplier_id"`
	SupplierName string     `json:"supplier_name"` // when it isn't a contact yet
	DepartmentID *uuid.UUID `json:"department_id"`
	NeededBy     datex.Date `json:"needed_by"`
	Reason       string     `json:"reason"`
	// PPN is none, excluded (added to the prices) or included in them.
	PPN           string      `json:"ppn"`
	Lines         []LineInput `json:"lines"`
	AttachmentIDs []uuid.UUID `json:"attachment_ids"`
	// Submit also sends it for approval.
	Submit bool `json:"submit"`
}

// LineInput is one thing to buy.
type LineInput struct {
	Description string     `json:"description"`
	CategoryID  *uuid.UUID `json:"category_id"`
	Qty         money.D    `json:"qty"`
	UnitID      *uuid.UUID `json:"unit_id"`
	UnitPrice   money.D    `json:"unit_price"`
}

type head struct {
	ID              uuid.UUID
	Number          string
	UserID          *uuid.UUID
	UserName        string
	DepartmentID    *uuid.UUID
	Title           string
	Reason          string
	SupplierID      *uuid.UUID
	SupplierName    string
	NeededBy        *time.Time
	PPN             string
	TransactionCode string
	Status          string
	Total           money.D
}

func (h head) mine(b tenancy.Business) bool { return h.UserID != nil && *h.UserID == b.UserID }

func (h head) summary() string { return strings.TrimSpace(h.Number + " Rp" + h.Total.StringFixed(0)) }

func load(ctx context.Context, q dbx.Querier, id uuid.UUID, lock bool) (head, error) {
	h := head{ID: id}
	sql := `SELECT r.number, r.user_id, COALESCE(u.name, ''), r.department_id, r.title, r.reason, r.supplier_id, r.supplier_name, r.needed_by, r.ppn, r.transaction_code, r.status, r.total
		FROM purchase_requests r LEFT JOIN users u ON u.id = r.user_id WHERE r.business_id = $1 AND r.id = $2`
	if lock {
		sql += ` FOR UPDATE OF r`
	}
	err := q.QueryRow(ctx, sql, tenancy.From(ctx).ID, id).Scan(&h.Number, &h.UserID, &h.UserName, &h.DepartmentID, &h.Title, &h.Reason,
		&h.SupplierID, &h.SupplierName, &h.NeededBy, &h.PPN, &h.TransactionCode, &h.Status, &h.Total)
	if dbx.IsNoRows(err) {
		return h, httpjson.ErrNotFound
	}
	return h, err
}

// canView reports whether the caller may see h. A draft is private to its
// author, and an approver only sees it once it was sent to them. An owner may
// decide on anything, so they see every request that was sent.
func canView(ctx context.Context, q dbx.Querier, h head) (bool, error) {
	b := tenancy.From(ctx)
	switch {
	case h.mine(b):
		return true, nil
	case h.Status == "draft":
		return false, nil
	case b.Role == "owner" || b.Can(tenancy.ModPurchases, tenancy.View):
		return true, nil
	}
	return approvals.Involved(ctx, q, Source, h.ID)
}

// visible loads a request the caller may see; any other is a 404, so ids
// can't be probed.
func visible(ctx context.Context, q dbx.Querier, id uuid.UUID, lock bool) (head, error) {
	h, err := load(ctx, q, id, lock)
	if err != nil {
		return h, err
	}
	ok, err := canView(ctx, q, h)
	if err == nil && !ok {
		err = httpjson.ErrNotFound
	}
	return h, err
}

// own loads a request of the caller for changing.
func own(ctx context.Context, q dbx.Querier, id uuid.UUID) (head, error) {
	h, err := load(ctx, q, id, true)
	if err == nil && !h.mine(tenancy.From(ctx)) {
		return h, httpjson.ErrNotFound
	}
	return h, err
}

func editable(status string) bool { return status == "draft" || status == "returned" }

var errNotEditable = httpjson.Conflict("not_editable", "take the request back before changing it")

func guardFile(ctx context.Context, q dbx.Querier, act app.FileAction, f app.File) error {
	b := tenancy.From(ctx)
	if f.EntityID == nil {
		if f.UploadedBy != nil && *f.UploadedBy == b.UserID {
			return nil
		}
		return httpjson.ErrNotFound
	}
	if act == app.FileView {
		_, err := visible(ctx, q, *f.EntityID, false)
		return err
	}
	h, err := load(ctx, q, *f.EntityID, act != app.FileAdd)
	switch {
	case err != nil:
		return err
	case !h.mine(b):
		return httpjson.ErrNotFound
	case !editable(h.Status):
		return errNotEditable
	}
	return nil
}

func lineField(i int, name string) string { return "lines." + strconv.Itoa(i) + "." + name }

// quote works out the totals. Lines still missing a quantity or price count
// as nothing, so a draft can be saved while it is being typed.
type quote struct {
	purchases.Order
	Code  string
	Lines []quoted
}

type quoted struct{ Amount, Cost money.D }

func price(ctx context.Context, q dbx.Querier, in Input) (quote, error) {
	b := tenancy.From(ctx)
	out := quote{Code: newSupplierCode, Lines: make([]quoted, len(in.Lines))}
	if in.SupplierID != nil {
		c, err := contacts.Get(ctx, q, b.ID, *in.SupplierID)
		if err == httpjson.ErrNotFound || (err == nil && !c.IsSupplier) {
			return out, httpjson.Invalid(map[string]string{"supplier_id": "not_found"})
		}
		if err != nil {
			return out, err
		}
		out.Code = c.PurchaseTransactionCode
	}
	var pkp bool
	if err := q.QueryRow(ctx, `SELECT is_pkp FROM businesses WHERE id = $1`, b.ID).Scan(&pkp); err != nil {
		return out, err
	}
	var lines []purchases.OrderLine
	var at []int
	for i, l := range in.Lines {
		out.Lines[i].Amount = money.Round2(l.Qty.Mul(l.UnitPrice))
		if l.Qty.IsPositive() && l.UnitPrice.IsPositive() {
			lines = append(lines, purchases.OrderLine{Qty: l.Qty, UnitPrice: l.UnitPrice})
			at = append(at, i)
		}
	}
	if len(lines) == 0 {
		return out, nil
	}
	o, err := purchases.Quote(ctx, q, today(), in.PPN, out.Code, lines)
	if err != nil {
		return out, err
	}
	out.Order = o
	for j, l := range lines {
		cost := l.Total
		if pkp {
			cost = cost.Sub(l.PPN)
		}
		out.Lines[at[j]].Cost = cost
	}
	return out, nil
}

func (in *Input) clean() error {
	f := map[string]string{}
	in.Reason, in.SupplierName = strings.TrimSpace(in.Reason), strings.TrimSpace(in.SupplierName)
	if len(in.Reason) > 2000 {
		f["reason"] = "too_long"
	}
	if len(in.SupplierName) > 200 {
		f["supplier_name"] = "too_long"
	}
	if in.SupplierID != nil {
		in.SupplierName = ""
	}
	switch in.PPN {
	case "":
		in.PPN = purchases.NoPPN
	case purchases.NoPPN, purchases.PPNExcluded, purchases.PPNIncluded:
	default:
		f["ppn"] = "invalid"
	}
	if len(in.Lines) > 100 {
		f["lines"] = "too_many"
	}
	limit := money.MustParse("1000000000000") // keeps totals inside numeric(20,2)
	for i := range in.Lines {
		l := &in.Lines[i]
		l.Description = strings.TrimSpace(l.Description)
		l.Qty, l.UnitPrice = l.Qty.Round(4), l.UnitPrice.Round(4)
		if len(l.Description) > 500 {
			f[lineField(i, "description")] = "too_long"
		}
		if l.Qty.IsNegative() || l.Qty.GreaterThan(limit) {
			f[lineField(i, "qty")] = "invalid"
		}
		if l.UnitPrice.IsNegative() || l.UnitPrice.GreaterThan(limit) || l.Qty.Mul(l.UnitPrice).GreaterThan(limit) {
			f[lineField(i, "unit_price")] = "invalid"
		}
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

// Save creates (id nil) or replaces the caller's request, and sends it when
// in.Submit is set.
func Save(ctx context.Context, d *app.Deps, q pgx.Tx, id *uuid.UUID, in Input) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	if err := in.clean(); err != nil {
		return uuid.Nil, err
	}
	if err := approvals.CheckDepartment(ctx, q, in.DepartmentID, false); err != nil {
		return uuid.Nil, err
	}
	p, err := price(ctx, q, in)
	if err != nil {
		return uuid.Nil, err
	}
	title := ""
	for _, l := range in.Lines {
		if title = l.Description; title != "" {
			break
		}
	}
	action := "create"
	var docID uuid.UUID
	if id == nil {
		if err := q.QueryRow(ctx, `INSERT INTO purchase_requests (business_id, user_id) VALUES ($1,$2) RETURNING id`, b.ID, b.UserID).Scan(&docID); err != nil {
			return uuid.Nil, err
		}
	} else {
		action, docID = "update", *id
		h, err := own(ctx, q, docID)
		if err != nil {
			return uuid.Nil, err
		}
		if !editable(h.Status) {
			return uuid.Nil, errNotEditable
		}
		if _, err := q.Exec(ctx, `DELETE FROM purchase_request_lines WHERE business_id = $1 AND request_id = $2`, b.ID, docID); err != nil {
			return uuid.Nil, err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_requests SET department_id = $3, title = $4, reason = $5, supplier_id = $6, supplier_name = $7, needed_by = $8,
			ppn = $9, transaction_code = $10, subtotal = $11, dpp = $12, ppn_amount = $13, total = $14, updated_at = now() WHERE business_id = $1 AND id = $2`,
		b.ID, docID, in.DepartmentID, title, in.Reason, in.SupplierID, in.SupplierName, in.NeededBy.Ptr(), in.PPN, p.Code, p.Subtotal, p.DPP, p.Order.PPN, p.Total); err != nil {
		return uuid.Nil, err
	}
	for i, l := range in.Lines {
		if _, err := q.Exec(ctx, `INSERT INTO purchase_request_lines (business_id, request_id, line_no, category_id, description, qty, unit_id, unit_price, amount, cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, b.ID, docID, i+1, l.CategoryID, l.Description, l.Qty, l.UnitID, l.UnitPrice, p.Lines[i].Amount, p.Lines[i].Cost); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return uuid.Nil, httpjson.Invalid(map[string]string{lineField(i, "category_id"): "not_found"})
			}
			return uuid.Nil, err
		}
	}
	// Only the caller's own uploads for this request, or for none yet.
	tag, err := q.Exec(ctx, `UPDATE attachments SET entity_id = $3 WHERE business_id = $1 AND id = ANY($2) AND entity = $4 AND uploaded_by = $5
		AND (entity_id IS NULL OR entity_id = $3)`, b.ID, in.AttachmentIDs, docID, Source, b.UserID)
	if err != nil {
		return uuid.Nil, err
	}
	if int(tag.RowsAffected()) != len(in.AttachmentIDs) {
		return uuid.Nil, httpjson.Invalid(map[string]string{"attachment_ids": "file_not_found"})
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: action, Entity: Source, EntityID: docID, Summary: title}); err != nil {
		return uuid.Nil, err
	}
	if in.Submit {
		return docID, Submit(ctx, d, q, docID)
	}
	return docID, nil
}

// Delete removes a draft that was never sent.
func Delete(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	h, err := own(ctx, q, id)
	if err != nil {
		return err
	}
	if h.Status != "draft" || h.Number != "" {
		return httpjson.Conflict("not_deletable", "a request that was sent once stays in the list")
	}
	b := tenancy.From(ctx)
	if _, err := q.Exec(ctx, `UPDATE attachments SET entity_id = NULL WHERE business_id = $1 AND entity = $2 AND entity_id = $3`, b.ID, Source, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `DELETE FROM purchase_requests WHERE business_id = $1 AND id = $2`, b.ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: Source, EntityID: id, Summary: h.Title})
}

// Submit checks the request is complete, numbers it and opens the approvals.
func Submit(ctx context.Context, d *app.Deps, q pgx.Tx, id uuid.UUID) error {
	b := tenancy.From(ctx)
	h, err := own(ctx, q, id)
	if err != nil {
		return err
	}
	if !editable(h.Status) {
		return errNotEditable
	}
	f := map[string]string{}
	if h.SupplierID == nil && h.SupplierName == "" {
		f["supplier_id"] = "required"
	}
	if h.Reason == "" {
		f["reason"] = "required"
	}
	if h.NeededBy != nil && h.NeededBy.Before(today()) {
		f["needed_by"] = "in_past"
	}
	if err := approvals.CheckDepartment(ctx, q, h.DepartmentID, true); err != nil {
		if e, ok := err.(*httpjson.Error); !ok || e.Fields == nil {
			return err
		}
		f["department_id"] = "required"
	}
	rows, err := q.Query(ctx, `SELECT l.category_id, c.id IS NOT NULL AND c.archived_at IS NULL, l.description, l.qty, l.unit_price, l.cost
		FROM purchase_request_lines l LEFT JOIN expense_categories c ON c.id = l.category_id
		WHERE l.business_id = $1 AND l.request_id = $2 ORDER BY l.line_no`, b.ID, id)
	if err != nil {
		return err
	}
	n := 0
	var parts []budgets.Part
	for ; rows.Next(); n++ {
		var cat *uuid.UUID
		var live bool
		var desc string
		var qty, unitPrice, cost money.D
		if err := rows.Scan(&cat, &live, &desc, &qty, &unitPrice, &cost); err != nil {
			rows.Close()
			return err
		}
		parts = append(parts, budgets.Part{CategoryID: cat, Amount: cost})
		if desc == "" {
			f[lineField(n, "description")] = "required"
		}
		if !live {
			f[lineField(n, "category_id")] = "required"
		}
		if !qty.IsPositive() {
			f[lineField(n, "qty")] = "must_be_positive"
		}
		if !unitPrice.IsPositive() {
			f[lineField(n, "unit_price")] = "must_be_positive"
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if n == 0 {
		f["lines"] = "required"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_request_lines l SET account_id = c.account_id FROM expense_categories c
		WHERE c.id = l.category_id AND l.business_id = $1 AND l.request_id = $2`, b.ID, id); err != nil {
		return err
	}
	rules, err := approvals.LoadSettings(ctx, q)
	if err != nil {
		return err
	}
	impact, err := budgets.Check(ctx, q, h.DepartmentID, Now(), parts, false)
	if err != nil {
		return err
	}
	over := budgets.Over(impact)
	if h.Number == "" {
		if h.Number, err = numbering.Next(ctx, q, b.ID, purchases.SourceOrder, today()); err != nil {
			return err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_requests SET number = $3, status = 'waiting', submitted_at = now(), over_budget = $4, updated_at = now() WHERE business_id = $1 AND id = $2`,
		b.ID, id, h.Number, over); err != nil {
		return err
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: "submit", Entity: Source, EntityID: id, Summary: h.summary()}); err != nil {
		return err
	}
	opened, err := approvals.Open(ctx, q, approvals.Request{Entity: Source, EntityID: id, DepartmentID: h.DepartmentID, SubmittedBy: b.UserID, Total: h.Total,
		Tiers: rules.PurchaseTiers, NeedOwner: over && rules.OverBudgetOwner})
	if err != nil {
		return err
	}
	if !opened { // an owner with nobody else to ask
		return approve(ctx, q, h)
	}
	return notifyApprovers(ctx, d, q, h)
}

// Withdraw takes a waiting request back to draft before it is decided.
func Withdraw(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	h, err := own(ctx, q, id)
	if err != nil {
		return err
	}
	if h.Status != "waiting" {
		return httpjson.Conflict("not_waiting", "this request was already decided or changed; reload it")
	}
	if err := approvals.Cancel(ctx, q, Source, id); err != nil {
		return err
	}
	return setStatus(ctx, q, h, "draft", "withdraw")
}

func setStatus(ctx context.Context, q dbx.Querier, h head, status, action string) error {
	if _, err := q.Exec(ctx, `UPDATE purchase_requests SET status = $3, updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, h.ID, status); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: Source, EntityID: h.ID, Summary: h.summary()})
}

// supplierFor returns the request's supplier, making a contact of a name that
// has none.
func supplierFor(ctx context.Context, q dbx.Querier, h head) (uuid.UUID, error) {
	if h.SupplierID != nil {
		return *h.SupplierID, nil
	}
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM contacts WHERE business_id = $1 AND is_supplier AND NOT is_archived AND lower(name) = lower($2) ORDER BY created_at LIMIT 1`,
		tenancy.From(ctx).ID, h.SupplierName).Scan(&id)
	if err == nil || !dbx.IsNoRows(err) {
		return id, err
	}
	c, err := contacts.Create(ctx, q, contacts.Request{Name: h.SupplierName, IsSupplier: true, IsPKP: h.PPN != purchases.NoPPN})
	return c.ID, err
}

// approve creates the purchase order after the last approval.
func approve(ctx context.Context, q dbx.Querier, h head) error {
	b := tenancy.From(ctx)
	supplier, err := supplierFor(ctx, q, h)
	if err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT description, account_id, qty, unit_id, unit_price FROM purchase_request_lines WHERE business_id = $1 AND request_id = $2 ORDER BY line_no`, b.ID, h.ID)
	if err != nil {
		return err
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l purchases.OrderLine, err error) {
		return l, r.Scan(&l.Description, &l.AccountID, &l.Qty, &l.UnitID, &l.UnitPrice)
	})
	if err != nil {
		return err
	}
	o, err := purchases.Quote(ctx, q, today(), h.PPN, h.TransactionCode, lines)
	if err != nil {
		return err
	}
	o.SupplierID, o.Memo = supplier, h.Reason
	if h.NeededBy != nil && !h.NeededBy.Before(today()) {
		o.ExpectedDate = datex.Of(*h.NeededBy)
	}
	if err := purchases.CreateApprovedOrder(ctx, q, &o, h.ID, h.Number, h.Total); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE purchase_requests SET approved_on = $3, supplier_id = $4 WHERE business_id = $1 AND id = $2`, b.ID, h.ID, today(), supplier); err != nil {
		return err
	}
	return setStatus(ctx, q, h, "approved", "approve")
}

// Decide approves, returns or rejects the waiting step. Returning and
// rejecting need a reason the employee can act on.
func Decide(ctx context.Context, d *app.Deps, q pgx.Tx, id, stepID uuid.UUID, decision, note string) error {
	note = strings.TrimSpace(note)
	if decision != "approved" && note == "" {
		return httpjson.Invalid(map[string]string{"note": "required"})
	}
	if len(note) > 1000 {
		return httpjson.Invalid(map[string]string{"note": "too_long"})
	}
	h, err := visible(ctx, q, id, true)
	if err != nil {
		return err
	}
	done, err := approvals.Decide(ctx, q, Source, id, stepID, decision, note)
	if err != nil {
		return err
	}
	switch {
	case decision == "returned":
		err = setStatus(ctx, q, h, "returned", "return")
	case decision == "rejected":
		err = setStatus(ctx, q, h, "rejected", "reject")
	case done:
		err = approve(ctx, q, h)
	default:
		if err = audit.Record(ctx, q, audit.Entry{Action: "approve", Entity: Source, EntityID: id, Summary: h.summary()}); err == nil {
			return notifyApprovers(ctx, d, q, h)
		}
	}
	if err != nil {
		return err
	}
	return notifySubmitter(ctx, d, q, h, decision, note)
}

// canUndo reports whether the caller may take back the latest decision: the
// one who made it, or someone who may void purchases.
func canUndo(ctx context.Context, q dbx.Querier, h head) (bool, error) {
	b := tenancy.From(ctx)
	if h.Status == "draft" {
		return false, nil
	}
	who, err := approvals.LastDecider(ctx, q, Source, h.ID)
	if err != nil {
		return false, err
	}
	if who == nil { // approved without steps
		return h.Status == "approved" && h.mine(b), nil
	}
	return *who == b.UserID || (h.Status == "approved" && !h.mine(b) && b.Can(tenancy.ModPurchases, tenancy.Delete)), nil
}

// Undo takes back the latest decision while nothing was built on it: not
// after the next approver decided, nor once the order is in use.
func Undo(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	h, err := visible(ctx, q, id, true)
	if err != nil {
		return err
	}
	ok, err := canUndo(ctx, q, h)
	if err != nil {
		return err
	}
	if !ok {
		return httpjson.ErrForbidden
	}
	if h.Status == "approved" {
		if err := purchases.DeleteApprovedOrder(ctx, q, id); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE purchase_requests SET approved_on = NULL WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id); err != nil {
			return err
		}
	}
	reopened, err := approvals.Reopen(ctx, q, Source, id)
	if err != nil {
		return err
	}
	status := "waiting"
	if !reopened {
		status = "draft"
	}
	return setStatus(ctx, q, h, status, "undo")
}

// Setup makes sure the business has categories to pick from.
func Setup(ctx context.Context, q dbx.Querier) error {
	return reimbursements.EnsureSetup(ctx, q, tenancy.From(ctx).ID)
}
