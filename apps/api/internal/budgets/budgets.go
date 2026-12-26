// Package budgets compares what departments spend with a monthly amount per
// expense category (PRO-2026). Budgets never block anything: a request that
// goes over one also needs an owner's approval (package approvals).
//
// What counts, always without PPN the business can credit:
//
//	spent     approved reimbursements, bills of approved purchase requests,
//	          and direct expenses that name a department
//	reserved  requests waiting for approval, and the part of an approved
//	          purchase order that isn't billed yet
//
// A request counts in the month it was sent, from waiting to billed, so
// approving it late doesn't move it to a month it wasn't planned in. A direct
// expense counts in the month of its date, in the first category that posts to
// its account. Bills without a purchase request are not counted: they have no
// department.
package budgets

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

var wib = time.FixedZone("WIB", 7*3600)

// MonthOf is the budget month t falls in, as its first day.
func MonthOf(t time.Time) time.Time {
	t = t.In(wib)
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// usageSQL gives what each department used per category in one month.
// $1 business, $2 and $3 the first day of the month and of the next.
const usageSQL = `
	WITH period AS (SELECT $2::date::timestamp AT TIME ZONE 'Asia/Jakarta' AS since, $3::date::timestamp AT TIME ZONE 'Asia/Jakarta' AS until),
	biz AS (SELECT is_pkp FROM businesses WHERE id = $1),
	first_category AS (
		SELECT DISTINCT ON (account_id) account_id, id FROM expense_categories
		WHERE business_id = $1 ORDER BY account_id, archived_at IS NOT NULL, position, id),
	orders AS (
		SELECT o.id, o.status, r.department_id, r.id AS request_id FROM purchase_requests r JOIN purchase_orders o ON o.business_id = r.business_id AND o.request_id = r.id, period
		WHERE r.business_id = $1 AND r.status = 'approved' AND o.status <> 'void' AND r.submitted_at >= since AND r.submitted_at < until),
	used AS (
		SELECT r.department_id, l.category_id, CASE WHEN r.status = 'waiting' THEN 0 ELSE l.amount END AS spent, CASE WHEN r.status = 'waiting' THEN l.amount ELSE 0 END AS reserved
		FROM reimbursements r JOIN reimbursement_lines l ON l.reimbursement_id = r.id, period
		WHERE r.business_id = $1 AND r.status IN ('waiting','approved','paid') AND r.submitted_at >= since AND r.submitted_at < until
	UNION ALL
		SELECT r.department_id, l.category_id, 0, l.cost
		FROM purchase_requests r JOIN purchase_request_lines l ON l.request_id = r.id, period
		WHERE r.business_id = $1 AND r.status = 'waiting' AND r.submitted_at >= since AND r.submitted_at < until
	UNION ALL
		SELECT o.department_id, c.category_id, 0,
			round((l.total - CASE WHEN biz.is_pkp THEN l.ppn ELSE 0 END) * GREATEST(l.qty - l.qty_billed, 0) / l.qty, 2)
		FROM biz, orders o JOIN purchase_order_lines l ON l.order_id = o.id
		CROSS JOIN LATERAL (SELECT rl.category_id FROM purchase_request_lines rl WHERE rl.request_id = o.request_id
			ORDER BY rl.account_id IS NOT DISTINCT FROM l.account_id DESC, rl.description = l.description DESC, rl.line_no LIMIT 1) c
		WHERE o.status <> 'closed'
	UNION ALL
		SELECT o.department_id, c.category_id, round(bl.cost * (bl.qty - bl.qty_returned) / bl.qty, 2), 0
		FROM orders o
		JOIN purchase_bills b ON b.business_id = $1 AND b.status <> 'void'
		JOIN purchase_bill_lines bl ON bl.bill_id = b.id
		LEFT JOIN purchase_order_lines l ON l.id = bl.order_line_id
		CROSS JOIN LATERAL (SELECT rl.category_id FROM purchase_request_lines rl WHERE rl.request_id = o.request_id
			ORDER BY rl.account_id IS NOT DISTINCT FROM COALESCE(l.account_id, bl.account_id) DESC, rl.description = COALESCE(l.description, bl.description) DESC, rl.line_no LIMIT 1) c
		WHERE COALESCE(l.order_id, b.order_id) = o.id
	UNION ALL
		SELECT e.department_id, c.id, l.total - CASE WHEN l.ppn_creditable THEN l.ppn ELSE 0 END, 0
		FROM expenses e JOIN expense_lines l ON l.expense_id = e.id JOIN first_category c ON c.account_id = l.account_id
		WHERE e.business_id = $1 AND e.status <> 'void' AND e.department_id IS NOT NULL AND e.date >= $2::date AND e.date < $3::date),
	totals AS (SELECT department_id, category_id, sum(spent) AS spent, sum(reserved) AS reserved FROM used
		WHERE department_id IS NOT NULL AND category_id IS NOT NULL GROUP BY 1, 2),
	planned AS (
		SELECT DISTINCT ON (department_id, category_id) department_id, category_id, amount FROM budgets
		WHERE business_id = $1 AND month <= $2::date ORDER BY department_id, category_id, month DESC)
	SELECT department_id, category_id, p.amount, COALESCE(t.spent, 0), COALESCE(t.reserved, 0)
	FROM totals t FULL JOIN (SELECT * FROM planned WHERE amount IS NOT NULL) p USING (department_id, category_id)`

type key struct{ department, category uuid.UUID }

// Use is one department's use of a category in a month.
type Use struct {
	Budget   *money.D // nil when there is no budget
	Spent    money.D
	Reserved money.D
}

func load(ctx context.Context, q dbx.Querier, month time.Time) (map[key]Use, error) {
	rows, err := q.Query(ctx, usageSQL, tenancy.From(ctx).ID, month, month.AddDate(0, 1, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[key]Use{}
	for rows.Next() {
		var k key
		var u Use
		if err := rows.Scan(&k.department, &k.category, &u.Budget, &u.Spent, &u.Reserved); err != nil {
			return nil, err
		}
		out[k] = u
	}
	return out, rows.Err()
}

// Part is what a request spends in one category.
type Part struct {
	CategoryID *uuid.UUID
	Amount     money.D
}

// Impact is what a request does to one budget.
type Impact struct {
	CategoryID   uuid.UUID `json:"category_id"`
	CategoryName string    `json:"category_name"`
	Over         bool      `json:"over"`
	// Amounts are left out for people who may not see the budget.
	*Amounts
}

// Amounts of a budget around a request. Used leaves the request out.
type Amounts struct {
	Month  time.Time `json:"month"`
	Budget money.D   `json:"budget"`
	Used   money.D   `json:"used"`
	This   money.D   `json:"this"`
	Left   money.D   `json:"left"` // after this request
}

// Check compares a request of a department with its budgets in the month of
// at. Categories without a budget are left out. counted says the request is
// waiting, so it is already among the reserved amounts.
func Check(ctx context.Context, q dbx.Querier, department *uuid.UUID, at time.Time, parts []Part, counted bool) ([]Impact, error) {
	out := []Impact{}
	if department == nil {
		return out, nil
	}
	sums := map[uuid.UUID]money.D{}
	var order []uuid.UUID
	for _, p := range parts {
		if p.CategoryID == nil || !p.Amount.IsPositive() {
			continue
		}
		if _, ok := sums[*p.CategoryID]; !ok {
			order = append(order, *p.CategoryID)
		}
		sums[*p.CategoryID] = sums[*p.CategoryID].Add(p.Amount)
	}
	if len(order) == 0 {
		return out, nil
	}
	month := MonthOf(at)
	uses, err := load(ctx, q, month)
	if err != nil {
		return nil, err
	}
	for _, id := range order {
		u := uses[key{*department, id}]
		if u.Budget == nil {
			continue
		}
		used := u.Spent.Add(u.Reserved)
		if counted {
			used = used.Sub(sums[id])
		}
		left := u.Budget.Sub(used).Sub(sums[id])
		im := Impact{CategoryID: id, Over: left.IsNegative(), Amounts: &Amounts{Month: month, Budget: *u.Budget, Used: used, This: sums[id], Left: left}}
		if err := q.QueryRow(ctx, `SELECT name FROM expense_categories WHERE business_id = $1 AND id = $2`, tenancy.From(ctx).ID, id).Scan(&im.CategoryName); err != nil {
			return nil, err
		}
		out = append(out, im)
	}
	return out, nil
}

// Over reports whether any budget is exceeded.
func Over(list []Impact) bool {
	return slices.ContainsFunc(list, func(i Impact) bool { return i.Over })
}

// Hide removes the amounts unless the caller may see the department's budget:
// finance, the department's head, or someone deciding on the request.
func Hide(ctx context.Context, q dbx.Querier, department *uuid.UUID, list []Impact, deciding bool) ([]Impact, error) {
	if deciding || len(list) == 0 || tenancy.From(ctx).Can(tenancy.ModExpenses, tenancy.View) {
		return list, nil
	}
	heads, err := headOf(ctx, q)
	if err != nil || (department != nil && slices.Contains(heads, *department)) {
		return list, err
	}
	for i := range list {
		list[i].Amounts = nil
	}
	return list, nil
}

func headOf(ctx context.Context, q dbx.Querier) ([]uuid.UUID, error) {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `SELECT id FROM departments WHERE business_id = $1 AND head_user_id = $2 AND archived_at IS NULL`, b.ID, b.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Row is a budget line of the report. Budget and Left are nil without a budget.
type Row struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Budget   *money.D  `json:"budget"`
	Spent    money.D   `json:"spent"`
	Reserved money.D   `json:"reserved"`
	Left     *money.D  `json:"left"`
}

func (r *Row) add(x Row) {
	if x.Budget == nil {
		return // what has no budget can't be compared with one
	}
	b := x.Budget.Add(money.Zero)
	if r.Budget != nil {
		b = r.Budget.Add(b)
	}
	r.Budget, r.Spent, r.Reserved = &b, r.Spent.Add(x.Spent), r.Reserved.Add(x.Reserved)
	left := b.Sub(r.Spent).Sub(r.Reserved)
	r.Left = &left
}

// Department is a department with the categories it has a budget for or spent
// in. Its totals cover the categories with a budget.
type Department struct {
	Row
	HeadName   string `json:"head_name"`
	Categories []Row  `json:"categories"`
}

// Report is a month of budgets.
type Report struct {
	Month       string       `json:"month"` // YYYY-MM
	Total       Row          `json:"total"`
	Departments []Department `json:"departments"`
	CanEdit     bool         `json:"can_edit"`
}

func canEdit(b tenancy.Business) bool { return b.Can(tenancy.ModLedger, tenancy.Edit) }

// Get reports a month: every department for finance, their own for a head.
func Get(ctx context.Context, q dbx.Querier, month time.Time) (Report, error) {
	b := tenancy.From(ctx)
	out := Report{Month: month.Format("2006-01"), Departments: []Department{}, CanEdit: canEdit(b)}
	var only []uuid.UUID
	if !b.Can(tenancy.ModExpenses, tenancy.View) {
		var err error
		if only, err = headOf(ctx, q); err != nil {
			return out, err
		}
		if len(only) == 0 {
			return out, httpjson.ErrForbidden
		}
	}
	uses, err := load(ctx, q, month)
	if err != nil {
		return out, err
	}
	type category struct {
		id   uuid.UUID
		name string
	}
	rows, err := q.Query(ctx, `SELECT id, name FROM expense_categories WHERE business_id = $1 ORDER BY archived_at IS NOT NULL, position, lower(name)`, b.ID)
	if err != nil {
		return out, err
	}
	cats, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c category, err error) { return c, r.Scan(&c.id, &c.name) })
	if err != nil {
		return out, err
	}
	rows, err = q.Query(ctx, `SELECT d.id, d.name, COALESCE(u.name, ''), d.archived_at IS NOT NULL FROM departments d LEFT JOIN users u ON u.id = d.head_user_id
		WHERE d.business_id = $1 ORDER BY d.archived_at IS NOT NULL, lower(d.name)`, b.ID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		d := Department{Categories: []Row{}}
		var archived bool
		if err := rows.Scan(&d.ID, &d.Name, &d.HeadName, &archived); err != nil {
			return out, err
		}
		if only != nil && !slices.Contains(only, d.ID) {
			continue
		}
		for _, c := range cats {
			u, ok := uses[key{d.ID, c.id}]
			if !ok {
				continue
			}
			row := Row{ID: c.id, Name: c.name, Budget: u.Budget, Spent: u.Spent, Reserved: u.Reserved}
			if u.Budget != nil {
				left := u.Budget.Sub(u.Spent).Sub(u.Reserved)
				row.Left = &left
			}
			d.Categories = append(d.Categories, row)
			d.add(row)
		}
		if archived && len(d.Categories) == 0 {
			continue
		}
		out.Total.add(d.Row)
		out.Departments = append(out.Departments, d)
	}
	return out, rows.Err()
}

// Item sets one budget. A nil Amount stops it.
type Item struct {
	DepartmentID uuid.UUID `json:"department_id"`
	CategoryID   uuid.UUID `json:"category_id"`
	Amount       *money.D  `json:"amount"`
}

// Set changes budgets from month on. Months that have their own amount later
// keep it.
func Set(ctx context.Context, q dbx.Querier, month time.Time, items []Item) error {
	b := tenancy.From(ctx)
	if len(items) == 0 {
		return httpjson.Invalid(map[string]string{"items": "required"})
	}
	if len(items) > 2000 {
		return httpjson.Invalid(map[string]string{"items": "too_many"})
	}
	for i, it := range items {
		if it.Amount != nil {
			if it.Amount.IsNegative() {
				return httpjson.Invalid(map[string]string{fmt.Sprintf("items.%d.amount", i): "negative"})
			}
			a := money.Round2(*it.Amount)
			items[i].Amount = &a
		}
		if _, err := q.Exec(ctx, `INSERT INTO budgets (business_id, department_id, category_id, month, amount) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (business_id, department_id, category_id, month) DO UPDATE SET amount = EXCLUDED.amount, updated_at = now()`,
			b.ID, it.DepartmentID, it.CategoryID, month, items[i].Amount); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Invalid(map[string]string{fmt.Sprintf("items.%d", i): "not_found"})
			}
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "budget", EntityID: b.ID, Summary: "Anggaran " + month.Format("01/2006"), Changes: items})
}

func init() {
	app.Register(app.Module{Name: "budgets", Mount: Mount})
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "get_budget", Module: tenancy.ModExpenses, Action: tenancy.View,
		Description: "Budgets of one month per department and expense category: budget, spent (in the books), reserved (requests waiting for approval and purchase orders not billed yet) and what is left. Creditable PPN is not counted. Totals cover the categories that have a budget."},
		func(ctx context.Context, d *app.Deps, in struct {
			Month string `json:"month,omitempty" jsonschema:"Month as YYYY-MM; this month when empty"`
		}) (Report, error) {
			month, err := parseMonth(in.Month)
			if err != nil {
				return Report{}, err
			}
			return Get(ctx, d.Pool, month)
		}))
}

func parseMonth(s string) (time.Time, error) {
	if s == "" {
		return MonthOf(time.Now()), nil
	}
	t, err := time.Parse("2006-01", s)
	if err != nil || t.Year() < 2000 || t.Year() > 2200 {
		return t, httpjson.Invalid(map[string]string{"month": "invalid"})
	}
	return t, nil
}

type handlers struct{ d *app.Deps }

// Mount adds /budgets. Get checks who may see what: a department head has no
// module for it.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	r.Method("GET", "/budgets", httpjson.Handler(h.get))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("PUT", "/budgets", httpjson.Handler(h.set))
}

func (h *handlers) respond(w http.ResponseWriter, r *http.Request, month time.Time) error {
	out, err := Get(r.Context(), h.d.Pool, month)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	month, err := parseMonth(r.URL.Query().Get("month"))
	if err != nil {
		return err
	}
	return h.respond(w, r, month)
}

func (h *handlers) set(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Month string `json:"month"`
		Items []Item `json:"items"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	month, err := parseMonth(in.Month)
	if err != nil {
		return err
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return Set(r.Context(), tx, month, in.Items) }); err != nil {
		return err
	}
	return h.respond(w, r, month)
}
