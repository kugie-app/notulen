// Package reimbursements lets employees claim back what they paid for the
// business (PRO-2026). A request (RMB) has one line per receipt; the employee
// picks a plain category and the category decides the account.
//
//	draft -> waiting -> approved -> paid
//	            |-> returned (fix and send again, same number)
//	            |-> rejected (final)
//
// Nothing is posted before the last approval (package approvals). Then
// (source_type "reimbursement"), dated the day it was approved:
//
//	Dr account of each line     what was spent
//	Cr employee_payable         total
//
// and when finance pays (source_type "reimbursement_payment", one payment
// per person): Dr employee_payable / Cr cash or bank.
//
// Privacy: a member sees their own requests and those they approve. Seeing
// everyone's needs view on expenses, and paying needs create on expenses.
package reimbursements

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/banking"
	"github.com/kugie-app/notulen/apps/api/internal/budgets"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Source types posted by this package. Source is also the entity name.
const (
	Source        = "reimbursement"
	SourcePayment = "reimbursement_payment"
)

func init() {
	numbering.Prefixes[Source] = "RMB"
	numbering.Prefixes[SourcePayment] = "RMBP"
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

// Input creates or replaces a draft. Drafts may be incomplete.
type Input struct {
	Title        string      `json:"title"`
	DepartmentID *uuid.UUID  `json:"department_id"`
	Lines        []LineInput `json:"lines"`
	// Submit also sends it for approval.
	Submit bool `json:"submit"`
}

// LineInput is one receipt.
type LineInput struct {
	Date            datex.Date `json:"date"`
	CategoryID      *uuid.UUID `json:"category_id"`
	Description     string     `json:"description"`
	Amount          money.D    `json:"amount"`
	AttachmentID    *uuid.UUID `json:"attachment_id"`
	NoReceiptReason string     `json:"no_receipt_reason"`
}

type head struct {
	ID           uuid.UUID
	Number       string
	UserID       *uuid.UUID
	UserName     string
	DepartmentID *uuid.UUID
	Title        string
	Status       string
	Total        money.D
	ApprovedOn   *time.Time
}

func (h head) mine(b tenancy.Business) bool { return h.UserID != nil && *h.UserID == b.UserID }

func (h head) summary() string { return strings.TrimSpace(h.Number + " Rp" + h.Total.StringFixed(0)) }

func load(ctx context.Context, q dbx.Querier, id uuid.UUID, lock bool) (head, error) {
	h := head{ID: id}
	sql := `SELECT r.number, r.user_id, COALESCE(u.name, ''), r.department_id, r.title, r.status, r.total, r.approved_on
		FROM reimbursements r LEFT JOIN users u ON u.id = r.user_id WHERE r.business_id = $1 AND r.id = $2`
	if lock {
		sql += ` FOR UPDATE OF r`
	}
	err := q.QueryRow(ctx, sql, tenancy.From(ctx).ID, id).Scan(&h.Number, &h.UserID, &h.UserName, &h.DepartmentID, &h.Title, &h.Status, &h.Total, &h.ApprovedOn)
	if dbx.IsNoRows(err) {
		return h, httpjson.ErrNotFound
	}
	return h, err
}

// canView reports whether the caller may see h. A draft is private to its
// author, and an approver only sees it once it was sent to them.
func canView(ctx context.Context, q dbx.Querier, h head) (bool, error) {
	b := tenancy.From(ctx)
	if h.mine(b) {
		return true, nil
	}
	if h.Status == "draft" {
		return false, nil
	}
	if b.Can(tenancy.ModExpenses, tenancy.View) {
		return true, nil
	}
	return approvals.Involved(ctx, q, Source, h.ID)
}

// own loads a request of the caller for changing. Someone else's is a 404, so
// ids can't be probed.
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
	h, err := load(ctx, q, *f.EntityID, act != app.FileView && act != app.FileAdd)
	if err != nil {
		return err
	}
	if act != app.FileView {
		if !h.mine(b) {
			return httpjson.ErrNotFound
		}
		if !editable(h.Status) {
			return errNotEditable
		}
		return nil
	}
	ok, err := canView(ctx, q, h)
	if err == nil && !ok {
		err = httpjson.ErrNotFound
	}
	return err
}

func lineField(i int, name string) string { return "lines." + strconv.Itoa(i) + "." + name }

// Save creates (id nil) or replaces the caller's request, and sends it when
// in.Submit is set.
func Save(ctx context.Context, d *app.Deps, q Tx, id *uuid.UUID, in Input) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	in.Title = strings.TrimSpace(in.Title)
	f := map[string]string{}
	if len(in.Title) > 200 {
		f["title"] = "too_long"
	}
	if len(in.Lines) > 100 {
		f["lines"] = "too_many"
	}
	total := money.Zero
	files := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for i := range in.Lines {
		l := &in.Lines[i]
		l.Description, l.NoReceiptReason = strings.TrimSpace(l.Description), strings.TrimSpace(l.NoReceiptReason)
		l.Amount = money.Round2(l.Amount)
		if l.Amount.IsNegative() {
			f[lineField(i, "amount")] = "negative"
		}
		if l.AttachmentID != nil {
			if seen[*l.AttachmentID] {
				f[lineField(i, "attachment_id")] = "used_twice"
			}
			seen[*l.AttachmentID] = true
			files = append(files, *l.AttachmentID)
		}
		total = total.Add(l.Amount)
	}
	if len(f) > 0 {
		return uuid.Nil, httpjson.Invalid(f)
	}
	if err := approvals.CheckDepartment(ctx, q, in.DepartmentID, false); err != nil {
		return uuid.Nil, err
	}
	var docID uuid.UUID
	if id == nil {
		if err := q.QueryRow(ctx, `INSERT INTO reimbursements (business_id, user_id, department_id, title, total) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			b.ID, b.UserID, in.DepartmentID, in.Title, total).Scan(&docID); err != nil {
			return uuid.Nil, err
		}
	} else {
		docID = *id
		h, err := own(ctx, q, docID)
		if err != nil {
			return uuid.Nil, err
		}
		if !editable(h.Status) {
			return uuid.Nil, errNotEditable
		}
		if _, err := q.Exec(ctx, `UPDATE reimbursements SET department_id = $3, title = $4, total = $5, updated_at = now() WHERE business_id = $1 AND id = $2`,
			b.ID, docID, in.DepartmentID, in.Title, total); err != nil {
			return uuid.Nil, err
		}
		if _, err := q.Exec(ctx, `DELETE FROM reimbursement_lines WHERE business_id = $1 AND reimbursement_id = $2`, b.ID, docID); err != nil {
			return uuid.Nil, err
		}
	}
	// Only the caller's own uploads for this request, or for none yet.
	tag, err := q.Exec(ctx, `UPDATE attachments SET entity_id = $3 WHERE business_id = $1 AND id = ANY($2) AND entity = $4 AND uploaded_by = $5
		AND (entity_id IS NULL OR entity_id = $3)`, b.ID, files, docID, Source, b.UserID)
	if err != nil {
		return uuid.Nil, err
	}
	if int(tag.RowsAffected()) != len(files) {
		return uuid.Nil, httpjson.Invalid(map[string]string{"lines": "receipt_not_found"})
	}
	for i, l := range in.Lines {
		if _, err := q.Exec(ctx, `INSERT INTO reimbursement_lines (business_id, reimbursement_id, line_no, date, category_id, description, amount, attachment_id, no_receipt_reason)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, b.ID, docID, i+1, l.Date.Ptr(), l.CategoryID, l.Description, l.Amount, l.AttachmentID, l.NoReceiptReason); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return uuid.Nil, httpjson.Invalid(map[string]string{lineField(i, "category_id"): "not_found"})
			}
			return uuid.Nil, err
		}
	}
	action := "create"
	if id != nil {
		action = "update"
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: action, Entity: Source, EntityID: docID, Summary: in.Title}); err != nil {
		return uuid.Nil, err
	}
	if in.Submit {
		return docID, Submit(ctx, d, q, docID)
	}
	return docID, nil
}

// Delete removes a draft that was never sent. Its files are removed from the
// document first by the web app; any left are dropped with it.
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
	if _, err := q.Exec(ctx, `DELETE FROM reimbursements WHERE business_id = $1 AND id = $2`, b.ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: Source, EntityID: id, Summary: h.Title})
}

// Submit checks the request is complete, numbers it and opens the approvals.
func Submit(ctx context.Context, d *app.Deps, q Tx, id uuid.UUID) error {
	b := tenancy.From(ctx)
	h, err := own(ctx, q, id)
	if err != nil {
		return err
	}
	if !editable(h.Status) {
		return errNotEditable
	}
	rules, err := approvals.LoadSettings(ctx, q)
	if err != nil {
		return err
	}
	f := map[string]string{}
	if h.Title == "" {
		f["title"] = "required"
	}
	if h.DepartmentID == nil {
		var any bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM departments WHERE business_id = $1 AND archived_at IS NULL)`, b.ID).Scan(&any); err != nil {
			return err
		}
		if any {
			f["department_id"] = "required"
		}
	}
	rows, err := q.Query(ctx, `SELECT l.date, l.category_id, c.archived_at IS NULL, l.description, l.amount, l.attachment_id, l.no_receipt_reason
		FROM reimbursement_lines l LEFT JOIN expense_categories c ON c.id = l.category_id
		WHERE l.business_id = $1 AND l.reimbursement_id = $2 ORDER BY l.line_no`, b.ID, id)
	if err != nil {
		return err
	}
	n := 0
	var parts []budgets.Part
	for ; rows.Next(); n++ {
		var date *time.Time
		var cat, file *uuid.UUID
		var live bool
		var desc, reason string
		var amt money.D
		if err := rows.Scan(&date, &cat, &live, &desc, &amt, &file, &reason); err != nil {
			rows.Close()
			return err
		}
		parts = append(parts, budgets.Part{CategoryID: cat, Amount: amt})
		switch {
		case date == nil:
			f[lineField(n, "date")] = "required"
		case date.After(today()):
			f[lineField(n, "date")] = "in_future"
		}
		if cat == nil || !live {
			f[lineField(n, "category_id")] = "required"
		}
		if desc == "" {
			f[lineField(n, "description")] = "required"
		}
		if !amt.IsPositive() {
			f[lineField(n, "amount")] = "must_be_positive"
		}
		if file == nil {
			if amt.GreaterThan(rules.ReceiptRequiredOver) {
				f[lineField(n, "attachment_id")] = "receipt_required"
			} else if reason == "" {
				f[lineField(n, "no_receipt_reason")] = "required"
			}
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
	if _, err := q.Exec(ctx, `UPDATE reimbursement_lines l SET account_id = c.account_id FROM expense_categories c
		WHERE c.id = l.category_id AND l.business_id = $1 AND l.reimbursement_id = $2`, b.ID, id); err != nil {
		return err
	}
	if h.Number == "" {
		if h.Number, err = numbering.Next(ctx, q, b.ID, Source, today()); err != nil {
			return err
		}
	}
	impact, err := budgets.Check(ctx, q, h.DepartmentID, Now(), parts, false)
	if err != nil {
		return err
	}
	over := budgets.Over(impact)
	if _, err := q.Exec(ctx, `UPDATE reimbursements SET number = $3, status = 'waiting', submitted_at = now(), over_budget = $4, updated_at = now() WHERE business_id = $1 AND id = $2`,
		b.ID, id, h.Number, over); err != nil {
		return err
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: "submit", Entity: Source, EntityID: id, Summary: h.summary()}); err != nil {
		return err
	}
	opened, err := approvals.Open(ctx, q, approvals.Request{Entity: Source, EntityID: id, DepartmentID: h.DepartmentID, SubmittedBy: b.UserID, Total: h.Total, Tiers: rules.ReimbursementTiers,
		NeedOwner: over && rules.OverBudgetOwner})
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
	if _, err := q.Exec(ctx, `UPDATE reimbursements SET status = $3, updated_at = now() WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, h.ID, status); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: Source, EntityID: h.ID, Summary: h.summary()})
}

// post writes (or rewrites) the journal of an approved request.
func post(ctx context.Context, q dbx.Querier, h head, date time.Time) error {
	b := tenancy.From(ctx)
	if err := EnsureSetup(ctx, q, b.ID); err != nil {
		return err
	}
	payable, err := ledger.Mapped(ctx, q, "employee_payable")
	if err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT account_id, sum(amount) FROM reimbursement_lines WHERE business_id = $1 AND reimbursement_id = $2
		GROUP BY account_id ORDER BY min(line_no)`, b.ID, h.ID)
	if err != nil {
		return err
	}
	var lines []ledger.Line
	for rows.Next() {
		var acct uuid.UUID
		var amt money.D
		if err := rows.Scan(&acct, &amt); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, ledger.Dr(acct, amt, h.Title))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	lines = append(lines, ledger.Cr(payable, h.Total, h.UserName))
	_, err = ledger.Repost(ctx, q, ledger.Entry{Date: date, SourceType: Source, SourceID: &h.ID, SourceNumber: h.Number, Memo: h.Title, Lines: lines})
	return err
}

func approve(ctx context.Context, q dbx.Querier, h head) error {
	date := today()
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if err := post(ctx, q, h, date); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE reimbursements SET approved_on = $3 WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, h.ID, date); err != nil {
		return err
	}
	return setStatus(ctx, q, h, "approved", "approve")
}

// Decide approves, returns or rejects the waiting step. Returning and
// rejecting need a reason the employee can act on.
func Decide(ctx context.Context, d *app.Deps, q Tx, id, stepID uuid.UUID, decision, note string) error {
	note = strings.TrimSpace(note)
	if decision != "approved" && note == "" {
		return httpjson.Invalid(map[string]string{"note": "required"})
	}
	if len(note) > 1000 {
		return httpjson.Invalid(map[string]string{"note": "too_long"})
	}
	h, err := load(ctx, q, id, true)
	if err != nil {
		return err
	}
	if ok, err := visibleToApprover(ctx, q, h); err != nil || !ok {
		if err == nil {
			err = httpjson.ErrNotFound
		}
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

func visibleToApprover(ctx context.Context, q dbx.Querier, h head) (bool, error) {
	if tenancy.From(ctx).Role == "owner" && h.Status != "draft" {
		return true, nil
	}
	return canView(ctx, q, h)
}

// canUndo reports whether the caller may take back the latest decision: the
// one who made it, or someone who may void expenses.
func canUndo(ctx context.Context, q dbx.Querier, h head) (bool, error) {
	b := tenancy.From(ctx)
	switch h.Status {
	case "waiting", "approved", "returned", "rejected":
	default:
		return false, nil
	}
	who, err := approvals.LastDecider(ctx, q, Source, h.ID)
	if err != nil {
		return false, err
	}
	if who == nil { // approved without steps
		return h.Status == "approved" && h.mine(b), nil
	}
	return *who == b.UserID || (h.Status == "approved" && !h.mine(b) && b.Can(tenancy.ModExpenses, tenancy.Delete)), nil
}

// Undo takes back the latest decision while nothing was built on it: not
// after payment, nor after the next approver decided. The journal is reversed.
func Undo(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	h, err := load(ctx, q, id, true)
	if err != nil {
		return err
	}
	if ok, err := canView(ctx, q, h); err != nil || !ok {
		if err == nil {
			err = httpjson.ErrNotFound
		}
		return err
	}
	if h.Status == "paid" {
		return httpjson.Conflict("already_paid", "void the payment first")
	}
	ok, err := canUndo(ctx, q, h)
	if err != nil {
		return err
	}
	if !ok {
		return httpjson.ErrForbidden
	}
	if h.Status == "approved" {
		if err := tenancy.CheckLockDate(ctx, *h.ApprovedOn); err != nil {
			return err
		}
		if err := ledger.ReverseSource(ctx, q, Source, id); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE reimbursements SET approved_on = NULL WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id); err != nil {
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

// AccountChange moves a line to another account.
type AccountChange struct {
	LineID    uuid.UUID `json:"line_id"`
	AccountID uuid.UUID `json:"account_id"`
}

// SetAccounts lets finance correct the accounts until the request is paid. An
// approved request is posted again.
func SetAccounts(ctx context.Context, q dbx.Querier, id uuid.UUID, changes []AccountChange) error {
	b := tenancy.From(ctx)
	h, err := load(ctx, q, id, true)
	if err != nil {
		return err
	}
	if h.Status == "draft" {
		return httpjson.ErrNotFound
	}
	if h.Status != "waiting" && h.Status != "approved" {
		return httpjson.Conflict("accounts_locked", "accounts can be changed until the request is paid")
	}
	for i, c := range changes {
		if err := CheckAccount(ctx, q, c.AccountID, fmt.Sprintf("lines.%d.account_id", i)); err != nil {
			return err
		}
		tag, err := q.Exec(ctx, `UPDATE reimbursement_lines SET account_id = $4 WHERE business_id = $1 AND reimbursement_id = $2 AND id = $3`, b.ID, id, c.LineID, c.AccountID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpjson.ErrNotFound
		}
	}
	if h.Status == "approved" {
		if err := tenancy.CheckLockDate(ctx, *h.ApprovedOn); err != nil {
			return err
		}
		if err := post(ctx, q, h, *h.ApprovedOn); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: Source, EntityID: id, Summary: h.summary(), Changes: changes})
}

// PayInput pays approved requests, one payment per person.
type PayInput struct {
	Date      datex.Date  `json:"date"`
	AccountID uuid.UUID   `json:"account_id"`
	IDs       []uuid.UUID `json:"reimbursement_ids"`
}

// Pay records that the money was sent.
func Pay(ctx context.Context, d *app.Deps, q Tx, in PayInput) ([]uuid.UUID, error) {
	b := tenancy.From(ctx)
	f := map[string]string{}
	if in.Date.IsZero() {
		f["date"] = "required"
	}
	if len(in.IDs) == 0 {
		f["reimbursement_ids"] = "required"
	}
	if len(f) > 0 {
		return nil, httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, in.Date.Time); err != nil {
		return nil, err
	}
	if _, err := banking.BankAccount(ctx, q, in.AccountID, "account_id"); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT id, number, user_id, total, status, approved_on FROM reimbursements
		WHERE business_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`, b.ID, in.IDs)
	if err != nil {
		return nil, err
	}
	type group struct {
		user    *uuid.UUID
		total   money.D
		ids     []uuid.UUID
		numbers []string
	}
	var groups []*group
	byUser := map[uuid.UUID]*group{}
	found := map[uuid.UUID]bool{}
	for rows.Next() {
		var h head
		if err := rows.Scan(&h.ID, &h.Number, &h.UserID, &h.Total, &h.Status, &h.ApprovedOn); err != nil {
			rows.Close()
			return nil, err
		}
		if h.Status == "draft" {
			continue
		}
		found[h.ID] = true
		if h.Status != "approved" {
			rows.Close()
			return nil, httpjson.Conflict("not_payable", h.Number+" is not waiting for payment")
		}
		if in.Date.Before(*h.ApprovedOn) {
			rows.Close()
			return nil, httpjson.Invalid(map[string]string{"date": "before_approval"})
		}
		key := uuid.Nil // people whose user is gone are paid together with no name
		if h.UserID != nil {
			key = *h.UserID
		}
		g := byUser[key]
		if g == nil {
			g = &group{user: h.UserID, total: money.Zero}
			byUser[key] = g
			groups = append(groups, g)
		}
		g.total = g.total.Add(h.Total)
		g.ids = append(g.ids, h.ID)
		g.numbers = append(g.numbers, h.Number)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range in.IDs {
		if !found[id] {
			return nil, httpjson.ErrNotFound
		}
	}
	payable, err := ledger.Mapped(ctx, q, "employee_payable")
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, g := range groups {
		number, err := numbering.Next(ctx, q, b.ID, SourcePayment, in.Date.Time)
		if err != nil {
			return nil, err
		}
		var pid uuid.UUID
		if err := q.QueryRow(ctx, `INSERT INTO reimbursement_payments (business_id, number, date, user_id, account_id, amount, payout_bank, payout_account)
			SELECT $1, $2, $3, $4, $5, $6, COALESCE(m.payout_bank, ''), COALESCE(m.payout_account, '')
			FROM (SELECT 1) x LEFT JOIN memberships m ON m.business_id = $1 AND m.user_id = $4 RETURNING id`,
			b.ID, number, in.Date.Time, g.user, in.AccountID, g.total).Scan(&pid); err != nil {
			return nil, err
		}
		var name string
		if g.user != nil {
			if err := q.QueryRow(ctx, `SELECT name FROM users WHERE id = $1`, *g.user).Scan(&name); err != nil {
				return nil, err
			}
		}
		list := strings.Join(g.numbers, ", ")
		if _, err := ledger.Post(ctx, q, ledger.Entry{Date: in.Date.Time, SourceType: SourcePayment, SourceID: &pid, SourceNumber: number,
			Memo: strings.TrimSpace("Pembayaran reimburse " + name), Lines: []ledger.Line{ledger.Dr(payable, g.total, list), ledger.Cr(in.AccountID, g.total, list)}}); err != nil {
			return nil, err
		}
		if _, err := q.Exec(ctx, `UPDATE reimbursements SET status = 'paid', payment_id = $3, updated_at = now() WHERE business_id = $1 AND id = ANY($2)`, b.ID, g.ids, pid); err != nil {
			return nil, err
		}
		if err := audit.Record(ctx, q, audit.Entry{Action: "create", Entity: SourcePayment, EntityID: pid, Summary: fmt.Sprintf("%s untuk %s Rp%s", number, list, g.total.StringFixed(0))}); err != nil {
			return nil, err
		}
		if err := notifyPaid(ctx, d, q, g.user, pid, list, g.total); err != nil {
			return nil, err
		}
		out = append(out, pid)
	}
	return out, nil
}

// VoidPayment reverses a payment; its requests wait to be paid again.
func VoidPayment(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var number string
	var date time.Time
	var voided *time.Time
	err := q.QueryRow(ctx, `SELECT number, date, voided_at FROM reimbursement_payments WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, id).Scan(&number, &date, &voided)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	if voided != nil {
		return httpjson.Conflict("payment_void", "this payment is already void")
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourcePayment, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE reimbursement_payments SET voided_at = now() WHERE business_id = $1 AND id = $2`, b.ID, id); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE reimbursements SET status = 'approved', payment_id = NULL, updated_at = now() WHERE business_id = $1 AND payment_id = $2`, b.ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: SourcePayment, EntityID: id, Summary: number})
}
