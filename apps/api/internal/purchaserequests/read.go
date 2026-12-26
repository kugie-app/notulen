package purchaserequests

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/budgets"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Line is one thing to buy.
type Line struct {
	ID           uuid.UUID  `json:"id"`
	Description  string     `json:"description"`
	CategoryID   *uuid.UUID `json:"category_id"`
	CategoryName string     `json:"category_name"`
	// Account is left out for members who may not see purchases.
	Account   string     `json:"account,omitempty"`
	Qty       money.D    `json:"qty"`
	UnitID    *uuid.UUID `json:"unit_id"`
	UnitName  string     `json:"unit_name"`
	UnitPrice money.D    `json:"unit_price"`
	Amount    money.D    `json:"amount"`
	cost      money.D
}

// File is an attached quotation.
type File struct {
	ID          uuid.UUID `json:"id"`
	FileName    string    `json:"file_name"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
}

// OrderRef is the purchase order a request became.
type OrderRef struct {
	ID     *uuid.UUID `json:"id"` // only when the caller may open it
	Status string     `json:"status"`
}

// Actions says what the caller may do now.
type Actions struct {
	Edit     bool `json:"edit"`
	Withdraw bool `json:"withdraw"`
	Delete   bool `json:"delete"`
	Decide   bool `json:"decide"`
	Undo     bool `json:"undo"`
}

// Row is a request in a list.
type Row struct {
	ID             uuid.UUID  `json:"id"`
	Number         string     `json:"number"`
	UserID         *uuid.UUID `json:"user_id"`
	UserName       string     `json:"user_name"`
	DepartmentID   *uuid.UUID `json:"department_id"`
	DepartmentName string     `json:"department_name"`
	SupplierID     *uuid.UUID `json:"supplier_id"`
	SupplierName   string     `json:"supplier_name"`
	Title          string     `json:"title"`
	LineCount      int        `json:"line_count"`
	Status         string     `json:"status"`
	Total          money.D    `json:"total"`
	NeededBy       *time.Time `json:"needed_by"`
	SubmittedAt    *time.Time `json:"submitted_at"`
	ApprovedOn     *time.Time `json:"approved_on"`
	CreatedAt      time.Time  `json:"created_at"`
	// Approvers names who it is waiting for, since WaitingSince.
	Approvers    []string   `json:"approvers"`
	WaitingSince *time.Time `json:"waiting_since"`
	// Note is the reason it was returned or rejected.
	Note      string `json:"note"`
	NoteBy    string `json:"note_by"`
	CanDecide bool   `json:"can_decide"`
	// OverBudget is how it was when the request was sent.
	OverBudget bool `json:"over_budget"`
}

// View is a full request.
type View struct {
	Row
	Reason   string           `json:"reason"`
	PPN      string           `json:"ppn"`
	Subtotal money.D          `json:"subtotal"`
	DPP      money.D          `json:"dpp"`
	PPNTotal money.D          `json:"ppn_total"`
	Lines    []Line           `json:"lines"`
	Files    []File           `json:"files"`
	Steps    []approvals.Step `json:"steps"`
	Order    *OrderRef        `json:"order"`
	// Budget is the effect on the department's budgets while it waits.
	Budget []budgets.Impact `json:"budget"`
	Can    Actions          `json:"can"`
}

const rowSelect = `
	SELECT r.id, r.number, r.user_id, COALESCE(u.name, ''), r.department_id, COALESCE(d.name, ''), r.supplier_id, COALESCE(c.name, r.supplier_name),
		r.title, (SELECT count(*) FROM purchase_request_lines l WHERE l.request_id = r.id), r.status, r.total, r.needed_by, r.submitted_at, r.approved_on, r.created_at,
		ARRAY(SELECT w.name FROM approval_waiting w WHERE w.business_id = r.business_id AND w.entity = 'purchase_request' AND w.entity_id = r.id ORDER BY w.name),
		(SELECT s.waiting_since FROM approval_steps s WHERE s.business_id = r.business_id AND s.entity = 'purchase_request' AND s.entity_id = r.id AND s.status = 'waiting'),
		COALESCE(n.note, ''), COALESCE(n.name, ''),
		EXISTS (SELECT 1 FROM approval_waiting w WHERE w.business_id = r.business_id AND w.entity = 'purchase_request' AND w.entity_id = r.id AND w.user_id = $2),
		r.over_budget
	FROM purchase_requests r
	LEFT JOIN users u ON u.id = r.user_id
	LEFT JOIN departments d ON d.id = r.department_id
	LEFT JOIN contacts c ON c.id = r.supplier_id
	LEFT JOIN LATERAL (SELECT s.note, du.name FROM approval_steps s LEFT JOIN users du ON du.id = s.decided_by
		WHERE s.business_id = r.business_id AND s.entity = 'purchase_request' AND s.entity_id = r.id AND s.status = r.status
		ORDER BY s.round DESC LIMIT 1) n ON r.status IN ('returned','rejected')
	WHERE r.business_id = $1`

func scanRow(row pgx.Row) (Row, error) {
	var x Row
	err := row.Scan(&x.ID, &x.Number, &x.UserID, &x.UserName, &x.DepartmentID, &x.DepartmentName, &x.SupplierID, &x.SupplierName,
		&x.Title, &x.LineCount, &x.Status, &x.Total, &x.NeededBy, &x.SubmittedAt, &x.ApprovedOn, &x.CreatedAt,
		&x.Approvers, &x.WaitingSince, &x.Note, &x.NoteBy, &x.CanDecide, &x.OverBudget)
	return x, err
}

// ListFilter picks a list. Scope is mine (default), approvals (waiting for
// the caller), decided (by the caller), or all (needs view on purchases).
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
		sql += ` AND r.user_id = $2`
	case "approvals":
		sql += ` AND r.status = 'waiting' AND EXISTS (SELECT 1 FROM approval_waiting w WHERE w.business_id = $1 AND w.entity = 'purchase_request' AND w.entity_id = r.id AND w.user_id = $2)`
		order = ` ORDER BY r.submitted_at, r.id`
	case "decided":
		sql += ` AND EXISTS (SELECT 1 FROM approval_steps s WHERE s.business_id = $1 AND s.entity = 'purchase_request' AND s.entity_id = r.id AND s.decided_by = $2)`
		order = ` ORDER BY r.updated_at DESC, r.id`
	case "all":
		if !b.Can(tenancy.ModPurchases, tenancy.View) {
			return nil, httpjson.ErrForbidden
		}
		sql += ` AND (r.status <> 'draft' OR r.user_id = $2)`
	default:
		return nil, httpjson.Invalid(map[string]string{"scope": "invalid"})
	}
	like := ""
	if s := strings.TrimSpace(f.Query); s != "" {
		like = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
	}
	sql += ` AND ($3 = '' OR r.status = $3) AND ($4 = '' OR r.number ILIKE $4 OR u.name ILIKE $4 OR COALESCE(c.name, r.supplier_name) ILIKE $4
		OR EXISTS (SELECT 1 FROM purchase_request_lines l WHERE l.request_id = r.id AND l.description ILIKE $4))` + order + ` LIMIT $5 OFFSET $6`
	rows, err := q.Query(ctx, sql, b.ID, b.UserID, f.Status, like, f.Limit, max(f.Offset, 0))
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

// Get loads a request the caller may see.
func Get(ctx context.Context, q dbx.Querier, id uuid.UUID) (View, error) {
	b := tenancy.From(ctx)
	v := View{Budget: []budgets.Impact{}}
	h, err := visible(ctx, q, id, false)
	if err != nil {
		return v, err
	}
	seesPurchases := b.Can(tenancy.ModPurchases, tenancy.View)
	if v.Row, err = scanRow(q.QueryRow(ctx, rowSelect+` AND r.id = $3`, b.ID, b.UserID, id)); err != nil {
		return v, err
	}
	if err := q.QueryRow(ctx, `SELECT reason, ppn, subtotal, dpp, ppn_amount FROM purchase_requests WHERE business_id = $1 AND id = $2`, b.ID, id).
		Scan(&v.Reason, &v.PPN, &v.Subtotal, &v.DPP, &v.PPNTotal); err != nil {
		return v, err
	}
	rows, err := q.Query(ctx, `
		SELECT l.id, l.description, l.category_id, COALESCE(c.name, ''), CASE WHEN $3 THEN COALESCE(a.code || ' ' || a.name, '') ELSE '' END,
			l.qty, l.unit_id, COALESCE(un.name, ''), l.unit_price, l.amount, l.cost
		FROM purchase_request_lines l
		LEFT JOIN expense_categories c ON c.id = l.category_id
		LEFT JOIN accounts a ON a.id = l.account_id
		LEFT JOIN units un ON un.id = l.unit_id
		WHERE l.business_id = $1 AND l.request_id = $2 ORDER BY l.line_no`, b.ID, id, seesPurchases)
	if err != nil {
		return v, err
	}
	if v.Lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (l Line, err error) {
		return l, r.Scan(&l.ID, &l.Description, &l.CategoryID, &l.CategoryName, &l.Account, &l.Qty, &l.UnitID, &l.UnitName, &l.UnitPrice, &l.Amount, &l.cost)
	}); err != nil {
		return v, err
	}
	rows, err = q.Query(ctx, `SELECT id, file_name, content_type, size_bytes FROM attachments WHERE business_id = $1 AND entity = $2 AND entity_id = $3 ORDER BY created_at, id`, b.ID, Source, id)
	if err != nil {
		return v, err
	}
	if v.Files, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (f File, err error) {
		return f, r.Scan(&f.ID, &f.FileName, &f.ContentType, &f.SizeBytes)
	}); err != nil {
		return v, err
	}
	if v.Steps, err = approvals.Steps(ctx, q, Source, id); err != nil {
		return v, err
	}
	if h.Status == "approved" {
		var o OrderRef
		err := q.QueryRow(ctx, `SELECT id, status FROM purchase_orders WHERE business_id = $1 AND request_id = $2`, b.ID, id).Scan(&o.ID, &o.Status)
		if err != nil && !dbx.IsNoRows(err) {
			return v, err
		}
		if err == nil {
			if !seesPurchases {
				o.ID = nil
			}
			v.Order = &o
		}
	}
	if err := v.Can.fill(ctx, q, h); err != nil {
		return v, err
	}
	if h.Status != "waiting" {
		return v, nil
	}
	parts := make([]budgets.Part, len(v.Lines))
	for i, l := range v.Lines {
		parts[i] = budgets.Part{CategoryID: l.CategoryID, Amount: l.cost}
	}
	if v.Budget, err = budgets.Check(ctx, q, v.DepartmentID, *v.SubmittedAt, parts, true); err != nil {
		return v, err
	}
	v.Budget, err = budgets.Hide(ctx, q, v.DepartmentID, v.Budget, v.Can.Decide)
	return v, err
}

func (a *Actions) fill(ctx context.Context, q dbx.Querier, h head) (err error) {
	b := tenancy.From(ctx)
	mine := h.mine(b) && b.Can(tenancy.ModReimbursements, tenancy.Edit)
	a.Edit = mine && editable(h.Status)
	a.Withdraw = mine && h.Status == "waiting"
	a.Delete = mine && h.Status == "draft" && h.Number == ""
	if h.Status == "waiting" {
		if a.Decide, err = approvals.CanDecide(ctx, q, Source, h.ID); err != nil {
			return err
		}
	}
	a.Undo, err = canUndo(ctx, q, h)
	return err
}
