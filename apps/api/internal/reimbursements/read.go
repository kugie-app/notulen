package reimbursements

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/budgets"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Duplicate points at another request using the same receipt file. ID is set
// only when the caller may open it.
type Duplicate struct {
	ID     *uuid.UUID `json:"id"`
	Number string     `json:"number"`
}

// Line is one receipt of a request.
type Line struct {
	ID              uuid.UUID  `json:"id"`
	Date            *time.Time `json:"date"`
	CategoryID      *uuid.UUID `json:"category_id"`
	CategoryName    string     `json:"category_name"`
	AccountID       *uuid.UUID `json:"account_id,omitempty"`
	AccountCode     string     `json:"account_code,omitempty"`
	AccountName     string     `json:"account_name,omitempty"`
	Description     string     `json:"description"`
	Amount          money.D    `json:"amount"`
	AttachmentID    *uuid.UUID `json:"attachment_id"`
	FileName        string     `json:"file_name"`
	ContentType     string     `json:"content_type"`
	NoReceiptReason string     `json:"no_receipt_reason"`
	Duplicate       *Duplicate `json:"duplicate"`
}

// JournalLine is one line of the live journals behind a request.
type JournalLine struct {
	EntryID uuid.UUID `json:"entry_id"`
	Number  string    `json:"number"`
	Date    time.Time `json:"date"`
	Source  string    `json:"source"`
	Account string    `json:"account"`
	Debit   money.D   `json:"debit"`
	Credit  money.D   `json:"credit"`
}

// Payment is how a request was paid.
type Payment struct {
	ID            uuid.UUID `json:"id"`
	Number        string    `json:"number"`
	Date          time.Time `json:"date"`
	Amount        money.D   `json:"amount"`
	AccountName   string    `json:"account_name,omitempty"`
	PayoutBank    string    `json:"payout_bank"`
	PayoutAccount string    `json:"payout_account"`
}

// Actions says what the caller may do now.
type Actions struct {
	Edit     bool `json:"edit"`
	Withdraw bool `json:"withdraw"`
	Delete   bool `json:"delete"`
	Decide   bool `json:"decide"`
	Undo     bool `json:"undo"`
	Accounts bool `json:"accounts"`
	Pay      bool `json:"pay"`
	VoidPay  bool `json:"void_payment"`
}

// Row is a request in a list.
type Row struct {
	ID             uuid.UUID  `json:"id"`
	Number         string     `json:"number"`
	UserID         *uuid.UUID `json:"user_id"`
	UserName       string     `json:"user_name"`
	DepartmentID   *uuid.UUID `json:"department_id"`
	DepartmentName string     `json:"department_name"`
	Title          string     `json:"title"`
	Status         string     `json:"status"`
	Total          money.D    `json:"total"`
	SubmittedAt    *time.Time `json:"submitted_at"`
	ApprovedOn     *time.Time `json:"approved_on"`
	PaidOn         *time.Time `json:"paid_on"`
	CreatedAt      time.Time  `json:"created_at"`
	Receipts       int        `json:"receipts"`
	// Approvers names who it is waiting for.
	Approvers []string `json:"approvers"`
	// WaitingSince is when the current step started waiting.
	WaitingSince *time.Time `json:"waiting_since"`
	// Note is the reason it was returned or rejected.
	Note      string `json:"note"`
	NoteBy    string `json:"note_by"`
	Payout    Payout `json:"payout"` // empty unless the caller may pay
	CanDecide bool   `json:"can_decide"`
	// OverBudget is how it was when the request was sent.
	OverBudget bool `json:"over_budget"`
}

// View is a full request.
type View struct {
	Row
	Lines   []Line           `json:"lines"`
	Steps   []approvals.Step `json:"steps"`
	Journal []JournalLine    `json:"journal"`
	Payment *Payment         `json:"payment"`
	// Budget is the effect on the department's budgets while it waits.
	Budget []budgets.Impact `json:"budget"`
	Can    Actions          `json:"can"`
}

const rowSelect = `
	SELECT r.id, r.number, r.user_id, COALESCE(u.name, ''), r.department_id, COALESCE(d.name, ''), r.title, r.status, r.total,
		r.submitted_at, r.approved_on, p.date, r.created_at,
		(SELECT count(*) FROM reimbursement_lines l WHERE l.reimbursement_id = r.id),
		ARRAY(SELECT w.name FROM approval_waiting w WHERE w.business_id = r.business_id AND w.entity = 'reimbursement' AND w.entity_id = r.id ORDER BY w.name),
		CASE WHEN r.status = 'waiting' THEN GREATEST(r.submitted_at, (SELECT max(s.decided_at) FROM approval_steps s WHERE s.business_id = r.business_id AND s.entity = 'reimbursement' AND s.entity_id = r.id)) END,
		COALESCE(n.note, ''), COALESCE(n.name, ''),
		CASE WHEN $2 THEN COALESCE(m.payout_bank, '') ELSE '' END, CASE WHEN $2 THEN COALESCE(m.payout_account, '') ELSE '' END,
		CASE WHEN $2 THEN COALESCE(m.payout_account_name, '') ELSE '' END,
		EXISTS (SELECT 1 FROM approval_waiting w WHERE w.business_id = r.business_id AND w.entity = 'reimbursement' AND w.entity_id = r.id AND w.user_id = $3), r.over_budget
	FROM reimbursements r
	LEFT JOIN users u ON u.id = r.user_id
	LEFT JOIN departments d ON d.id = r.department_id
	LEFT JOIN reimbursement_payments p ON p.id = r.payment_id
	LEFT JOIN memberships m ON m.business_id = r.business_id AND m.user_id = r.user_id
	LEFT JOIN LATERAL (SELECT s.note, du.name FROM approval_steps s LEFT JOIN users du ON du.id = s.decided_by
		WHERE s.business_id = r.business_id AND s.entity = 'reimbursement' AND s.entity_id = r.id AND s.status = r.status
		ORDER BY s.round DESC LIMIT 1) n ON r.status IN ('returned','rejected')
	WHERE r.business_id = $1`

func scanRow(row interface{ Scan(...any) error }) (Row, error) {
	var x Row
	err := row.Scan(&x.ID, &x.Number, &x.UserID, &x.UserName, &x.DepartmentID, &x.DepartmentName, &x.Title, &x.Status, &x.Total,
		&x.SubmittedAt, &x.ApprovedOn, &x.PaidOn, &x.CreatedAt, &x.Receipts, &x.Approvers, &x.WaitingSince, &x.Note, &x.NoteBy,
		&x.Payout.Bank, &x.Payout.Account, &x.Payout.AccountName, &x.CanDecide, &x.OverBudget)
	return x, err
}

func canPay(b tenancy.Business) bool { return b.Can(tenancy.ModExpenses, tenancy.Create) }

// ListFilter picks a list. Scope is mine (default), approvals (waiting for
// the caller), decided (by the caller), or all (needs view on expenses).
type ListFilter struct {
	Scope  string
	Status string
	Query  string
	Limit  int
	Offset int
}

// List returns requests, newest first; approvals come longest waiting first.
func List(ctx context.Context, q dbx.Querier, f ListFilter) ([]Row, error) {
	b := tenancy.From(ctx)
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	sql, order := rowSelect, ` ORDER BY COALESCE(r.submitted_at, r.created_at) DESC, r.id`
	switch f.Scope {
	case "", "mine":
		sql += ` AND r.user_id = $3`
	case "approvals":
		sql += ` AND r.status = 'waiting' AND EXISTS (SELECT 1 FROM approval_waiting w WHERE w.business_id = $1 AND w.entity = 'reimbursement' AND w.entity_id = r.id AND w.user_id = $3)`
		order = ` ORDER BY r.submitted_at, r.id`
	case "decided":
		sql += ` AND EXISTS (SELECT 1 FROM approval_steps s WHERE s.business_id = $1 AND s.entity = 'reimbursement' AND s.entity_id = r.id AND s.decided_by = $3)`
		order = ` ORDER BY r.updated_at DESC, r.id`
	case "all":
		if !b.Can(tenancy.ModExpenses, tenancy.View) {
			return nil, httpjson.ErrForbidden
		}
		sql += ` AND (r.status <> 'draft' OR r.user_id = $3)`
	default:
		return nil, httpjson.Invalid(map[string]string{"scope": "invalid"})
	}
	like := ""
	if s := strings.TrimSpace(f.Query); s != "" {
		like = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
	}
	sql += ` AND ($4 = '' OR r.status = $4) AND ($5 = '' OR r.number ILIKE $5 OR r.title ILIKE $5 OR u.name ILIKE $5)` + order + ` LIMIT $6 OFFSET $7`
	rows, err := q.Query(ctx, sql, b.ID, canPay(b), b.UserID, f.Status, like, f.Limit, max(f.Offset, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Row{}
	for rows.Next() {
		x, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Counts are the numbers beside the menu entries.
type Counts struct {
	Approvals int `json:"approvals"` // requests of any kind waiting for the caller
	Returned  int `json:"returned"`  // the caller's, to fix
	// ReturnedPurchases are the caller's purchase requests to fix.
	ReturnedPurchases int `json:"returned_purchases"`
	Payable           int `json:"payable"` // approved, for whoever pays
	// Approver is true for anyone who takes, or has taken, approval steps, so
	// the queue shows in their menu when it is empty too.
	Approver bool `json:"approver"`
}

// Count returns the caller's menu numbers.
func Count(ctx context.Context, q dbx.Querier) (Counts, error) {
	b := tenancy.From(ctx)
	var c Counts
	err := q.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM approval_waiting WHERE business_id = $1 AND user_id = $2),
		(SELECT count(*) FROM reimbursements WHERE business_id = $1 AND user_id = $2 AND status = 'returned'),
		(SELECT count(*) FROM purchase_requests WHERE business_id = $1 AND user_id = $2 AND status = 'returned'),
		CASE WHEN $3 THEN (SELECT count(*) FROM reimbursements WHERE business_id = $1 AND status = 'approved') ELSE 0 END,
		$4 OR EXISTS (SELECT 1 FROM departments WHERE business_id = $1 AND head_user_id = $2)
			OR EXISTS (SELECT 1 FROM approval_steps WHERE business_id = $1 AND decided_by = $2)`,
		b.ID, b.UserID, canPay(b), b.Role == "owner" || b.Role == "admin" || b.Role == "accountant").Scan(&c.Approvals, &c.Returned, &c.ReturnedPurchases, &c.Payable, &c.Approver)
	return c, err
}

// Get loads a request the caller may see.
func Get(ctx context.Context, q dbx.Querier, id uuid.UUID) (View, error) {
	b := tenancy.From(ctx)
	h, err := load(ctx, q, id, false)
	if err != nil {
		return View{}, err
	}
	if ok, err := visibleToApprover(ctx, q, h); err != nil || !ok {
		if err == nil {
			err = httpjson.ErrNotFound
		}
		return View{}, err
	}
	seesBooks := b.Can(tenancy.ModExpenses, tenancy.View)
	v := View{Lines: []Line{}, Journal: []JournalLine{}}
	if v.Row, err = scanRow(q.QueryRow(ctx, rowSelect+` AND r.id = $4`, b.ID, canPay(b) || h.mine(b), b.UserID, id)); err != nil {
		return v, err
	}
	rows, err := q.Query(ctx, `
		SELECT l.id, l.date, l.category_id, COALESCE(c.name, ''), l.account_id, COALESCE(a.code, ''), COALESCE(a.name, ''), l.description, l.amount,
			l.attachment_id, COALESCE(f.file_name, ''), COALESCE(f.content_type, ''), l.no_receipt_reason, dup.id, COALESCE(dup.number, ''), COALESCE(dup.user_id = $3, false)
		FROM reimbursement_lines l
		LEFT JOIN expense_categories c ON c.id = l.category_id
		LEFT JOIN accounts a ON a.id = l.account_id
		LEFT JOIN attachments f ON f.id = l.attachment_id
		LEFT JOIN LATERAL (
			SELECT o.id, o.number, o.user_id FROM attachments f2 JOIN reimbursement_lines l2 ON l2.attachment_id = f2.id JOIN reimbursements o ON o.id = l2.reimbursement_id
			WHERE f2.business_id = $1 AND f.sha256 <> '' AND f2.sha256 = f.sha256 AND l2.id <> l.id AND o.status <> 'rejected' AND (o.status <> 'draft' OR o.user_id = $3)
			ORDER BY o.created_at LIMIT 1) dup ON true
		WHERE l.business_id = $1 AND l.reimbursement_id = $2 ORDER BY l.line_no`, b.ID, id, b.UserID)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var l Line
		var dupID *uuid.UUID
		var dupNumber string
		var dupMine bool
		if err := rows.Scan(&l.ID, &l.Date, &l.CategoryID, &l.CategoryName, &l.AccountID, &l.AccountCode, &l.AccountName, &l.Description, &l.Amount,
			&l.AttachmentID, &l.FileName, &l.ContentType, &l.NoReceiptReason, &dupID, &dupNumber, &dupMine); err != nil {
			rows.Close()
			return v, err
		}
		if dupID != nil {
			l.Duplicate = &Duplicate{Number: dupNumber}
			if dupMine || seesBooks {
				l.Duplicate.ID = dupID
			}
		}
		if !seesBooks {
			l.AccountID, l.AccountCode, l.AccountName = nil, "", ""
		}
		v.Lines = append(v.Lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return v, err
	}
	if v.Steps, err = approvals.Steps(ctx, q, Source, id); err != nil {
		return v, err
	}
	if v.Status == "paid" {
		var p Payment
		if err := q.QueryRow(ctx, `SELECT p.id, p.number, p.date, p.amount, a.name, p.payout_bank, p.payout_account FROM reimbursements r
			JOIN reimbursement_payments p ON p.id = r.payment_id JOIN accounts a ON a.id = p.account_id WHERE r.business_id = $1 AND r.id = $2`, b.ID, id).
			Scan(&p.ID, &p.Number, &p.Date, &p.Amount, &p.AccountName, &p.PayoutBank, &p.PayoutAccount); err != nil {
			return v, err
		}
		if !seesBooks {
			p.AccountName = ""
		}
		if !canPay(b) && !h.mine(b) {
			p.PayoutBank, p.PayoutAccount = "", ""
		}
		v.Payment = &p
	}
	if seesBooks {
		if v.Journal, err = journal(ctx, q, id, v.Payment); err != nil {
			return v, err
		}
	}
	if err := v.Can.fill(ctx, q, h); err != nil {
		return v, err
	}
	v.Budget = []budgets.Impact{}
	if v.Status == "waiting" {
		parts := make([]budgets.Part, len(v.Lines))
		for i, l := range v.Lines {
			parts[i] = budgets.Part{CategoryID: l.CategoryID, Amount: l.Amount}
		}
		if v.Budget, err = budgets.Check(ctx, q, v.DepartmentID, *v.SubmittedAt, parts, true); err != nil {
			return v, err
		}
		v.Budget, err = budgets.Hide(ctx, q, v.DepartmentID, v.Budget, v.Can.Decide)
	}
	return v, err
}

func (a *Actions) fill(ctx context.Context, q dbx.Querier, h head) (err error) {
	b := tenancy.From(ctx)
	mine := h.mine(b)
	a.Edit = mine && editable(h.Status) && b.Can(tenancy.ModReimbursements, tenancy.Edit)
	a.Withdraw = mine && h.Status == "waiting" && b.Can(tenancy.ModReimbursements, tenancy.Edit)
	a.Delete = mine && h.Status == "draft" && h.Number == "" && b.Can(tenancy.ModReimbursements, tenancy.Edit)
	a.Accounts = (h.Status == "waiting" || h.Status == "approved") && b.Can(tenancy.ModExpenses, tenancy.Edit)
	a.Pay = h.Status == "approved" && canPay(b)
	a.VoidPay = h.Status == "paid" && b.Can(tenancy.ModExpenses, tenancy.Delete)
	if h.Status == "waiting" {
		if a.Decide, err = approvals.CanDecide(ctx, q, Source, h.ID); err != nil {
			return err
		}
	}
	a.Undo, err = canUndo(ctx, q, h)
	return err
}

func journal(ctx context.Context, q dbx.Querier, id uuid.UUID, p *Payment) ([]JournalLine, error) {
	ids := []uuid.UUID{id}
	if p != nil {
		ids = append(ids, p.ID)
	}
	rows, err := q.Query(ctx, `SELECT e.id, e.number, e.date, e.source_type, a.code || ' ' || a.name, l.debit, l.credit
		FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id JOIN accounts a ON a.id = l.account_id
		WHERE e.business_id = $1 AND e.source_type IN ('reimbursement','reimbursement_payment') AND e.source_id = ANY($2) AND e.reversed_by IS NULL AND e.reversal_of IS NULL
		ORDER BY e.source_type, l.line_no`, tenancy.From(ctx).ID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JournalLine{}
	for rows.Next() {
		var l JournalLine
		if err := rows.Scan(&l.EntryID, &l.Number, &l.Date, &l.Source, &l.Account, &l.Debit, &l.Credit); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
