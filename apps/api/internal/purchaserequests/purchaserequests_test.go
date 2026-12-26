package purchaserequests_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type obj = map[string]any

type impact struct {
	Name   string  `json:"category_name"`
	Over   bool    `json:"over"`
	Budget *string `json:"budget"`
	Used   string  `json:"used"`
	Left   string  `json:"left"`
}

type view struct {
	ID         uuid.UUID `json:"id"`
	Number     string    `json:"number"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`
	Total      string    `json:"total"`
	DPP        string    `json:"dpp"`
	PPNTotal   string    `json:"ppn_total"`
	SupplierID string    `json:"supplier_id"`
	OverBudget bool      `json:"over_budget"`
	Lines      []struct {
		Account string `json:"account"`
	} `json:"lines"`
	Files []obj `json:"files"`
	Steps []struct {
		ID     uuid.UUID `json:"id"`
		Round  int       `json:"round"`
		Kind   string    `json:"kind"`
		Status string    `json:"status"`
	} `json:"steps"`
	Order *struct {
		ID     *uuid.UUID `json:"id"`
		Status string     `json:"status"`
	} `json:"order"`
	Budget []impact        `json:"budget"`
	Can    map[string]bool `json:"can"`
}

func (v view) kinds() string {
	var out []string
	last := 0
	for _, s := range v.Steps {
		if s.Round != last {
			out, last = nil, s.Round
		}
		out = append(out, s.Kind)
	}
	return strings.Join(out, ",")
}

func (v view) waiting() uuid.UUID {
	for _, s := range v.Steps {
		if s.Status == "waiting" {
			return s.ID
		}
	}
	return uuid.Nil
}

type team struct {
	t                            *testing.T
	owner, head, fin, emp, other *apitest.Client
	empID                        uuid.UUID
	dept                         uuid.UUID
	cat                          map[string]uuid.UUID
}

func newTeam(t *testing.T) *team {
	t.Helper()
	x := &team{t: t, owner: apitest.New(t), cat: map[string]uuid.UUID{}}
	var headID uuid.UUID
	x.head, headID = x.owner.Join("employee", "Kepala")
	x.fin, _ = x.owner.Join("accountant", "Keuangan")
	x.emp, x.empID = x.owner.Join("employee", "Karyawan")
	x.other, _ = x.owner.Join("employee", "Rekan")
	var ds []struct {
		ID uuid.UUID `json:"id"`
	}
	x.owner.Do("POST", x.owner.B("/departments"), obj{"name": "Operasional", "head_user_id": headID, "member_ids": []uuid.UUID{x.empID}}, &ds)
	x.dept = ds[0].ID
	var opt struct {
		Categories []struct {
			ID   uuid.UUID
			Name string
		} `json:"categories"`
		DepartmentID *uuid.UUID `json:"department_id"`
	}
	x.emp.Do("GET", x.emp.B("/purchase-requests/options"), nil, &opt)
	if len(opt.Categories) == 0 || opt.DepartmentID == nil || *opt.DepartmentID != x.dept {
		t.Fatalf("options %+v", opt)
	}
	for _, c := range opt.Categories {
		x.cat[c.Name] = c.ID
	}
	return x
}

func today() string { return time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02") }
func month() string { return today()[:7] }

func (x *team) input(price string, more ...obj) obj {
	in := obj{"supplier_name": "PT Kemasan Prima", "department_id": x.dept, "reason": "Mesin lama sering macet", "ppn": "none", "submit": true, "lines": []obj{
		{"description": "Mesin seal", "category_id": x.cat["Pemeliharaan"], "qty": "1", "unit_price": price}}}
	for _, m := range more {
		for k, v := range m {
			in[k] = v
		}
	}
	return in
}

func (x *team) submit(price string, more ...obj) view {
	x.t.Helper()
	var v view
	x.emp.Do("POST", x.emp.B("/purchase-requests"), x.input(price, more...), &v)
	return v
}

func (x *team) act(c *apitest.Client, v view, what, note string) view {
	x.t.Helper()
	var out view
	c.Do("POST", c.B("/purchase-requests/"+v.ID.String()+"/"+what), obj{"step_id": v.waiting(), "note": note}, &out)
	return out
}

func (x *team) budget(amount string) {
	x.t.Helper()
	x.fin.Do("PUT", x.fin.B("/budgets"), obj{"month": month(), "items": []obj{{"department_id": x.dept, "category_id": x.cat["Pemeliharaan"], "amount": amount}}}, nil)
}

type report struct {
	Departments []struct {
		Categories []struct {
			Name     string  `json:"name"`
			Budget   *string `json:"budget"`
			Spent    string  `json:"spent"`
			Reserved string  `json:"reserved"`
			Left     *string `json:"left"`
		} `json:"categories"`
		Budget *string `json:"budget"`
	} `json:"departments"`
	CanEdit bool `json:"can_edit"`
}

// used checks what the department spent, reserved and has left on maintenance.
func (x *team) used(spent, reserved, left string) {
	x.t.Helper()
	var r report
	x.fin.Do("GET", x.fin.B("/budgets?month="+month()), nil, &r)
	for _, c := range r.Departments[0].Categories {
		if c.Name == "Pemeliharaan" {
			if !same(c.Spent, spent) || !same(c.Reserved, reserved) || c.Left == nil || !same(*c.Left, left) {
				x.t.Errorf("budget: spent %s reserved %s left %v, want %s %s %s", c.Spent, c.Reserved, *c.Left, spent, reserved, left)
			}
			return
		}
	}
	x.t.Errorf("no budget row in %+v", r)
}

func trim(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
func same(a, b string) bool { return trim(a) == trim(b) }

func want(t *testing.T, c *apitest.Client, method, path string, body any, status int, code string) {
	t.Helper()
	st, b := c.Raw(method, c.B(path), body)
	if st != status || !strings.Contains(string(b), code) {
		t.Errorf("%s %s: got %d %s, want %d %s", method, path, st, b, status, code)
	}
}

func TestApprovalCreatesTheOrder(t *testing.T) {
	x := newTeam(t)
	x.budget("40000000")
	v := x.submit("30000000", obj{"ppn": "excluded"})
	if v.Status != "waiting" || !strings.HasPrefix(v.Number, "PO/") || v.kinds() != "head,finance,owner" || !same(v.Total, "33300000") || !same(v.PPNTotal, "3300000") || v.Title != "Mesin seal" {
		t.Fatalf("submitted %+v", v)
	}
	// Not PKP: PPN is part of the cost.
	x.used("0", "33300000", "6700000")
	if len(v.Budget) != 1 || v.Budget[0].Over || v.Budget[0].Budget != nil {
		t.Fatalf("an employee sees within or over, no amounts: %+v", v.Budget)
	}
	want(t, x.other, "GET", "/purchase-requests/"+v.ID.String(), nil, 404, "")
	want(t, x.emp, "GET", "/purchase-requests?scope=all", nil, 403, "")
	want(t, x.emp, "GET", "/budgets", nil, 403, "")
	want(t, x.emp, "POST", "/purchase-requests/"+v.ID.String()+"/approve", obj{"step_id": v.waiting()}, 403, "")
	want(t, x.head, "GET", "/reimbursements/counts", nil, 200, `"approvals":1`)
	x.head.Do("GET", x.head.B("/purchase-requests/"+v.ID.String()), nil, &v)
	if !v.Can["decide"] || v.Budget[0].Budget == nil || !same(v.Budget[0].Used, "0") || !same(v.Budget[0].Left, "6700000") {
		t.Fatalf("head sees %+v", v)
	}
	want(t, x.head, "GET", "/budgets", nil, 200, "Operasional")
	first := v
	v = x.act(x.head, v, "approve", "")
	want(t, x.owner, "POST", "/purchase-requests/"+v.ID.String()+"/approve", obj{"step_id": first.waiting()}, 409, "not_waiting")
	want(t, x.fin, "GET", "/purchase-orders", nil, 200, "[]")
	x.fin.Do("GET", x.fin.B("/purchase-requests/"+v.ID.String()), nil, &v)
	v = x.act(x.fin, v, "approve", "")
	v = x.act(x.owner, v, "approve", "")
	if v.Status != "approved" || v.Order == nil || v.Order.ID == nil || v.Order.Status != "open" || v.SupplierID == "" {
		t.Fatalf("approved %+v", v)
	}
	order := "/purchase-orders/" + v.Order.ID.String()
	var o obj
	x.fin.Do("GET", x.fin.B(order), nil, &o)
	if o["number"] != v.Number || !same(o["total"].(string), "33300000") || o["supplier_name"] != "PT Kemasan Prima" || o["request_id"] != v.ID.String() {
		t.Fatalf("order %+v", o)
	}
	x.used("0", "33300000", "6700000")

	// The order can get cheaper, not dearer, and stays with its supplier.
	line := o["lines"].([]any)[0].(map[string]any)
	edit := func(price string, supplier any) obj {
		return obj{"supplier_id": supplier, "date": today(), "prices_include_tax": false, "transaction_code": "04",
			"lines": []obj{{"account_id": line["account_id"], "description": line["description"], "qty": "1", "unit_price": price, "tax_ids": line["tax_ids"]}}}
	}
	want(t, x.fin, "PUT", order, edit("30000100", o["supplier_id"]), 409, "above_approved")
	var other obj
	x.fin.Do("POST", x.fin.B("/contacts"), obj{"name": "CV Lain", "is_supplier": true}, &other)
	want(t, x.fin, "PUT", order, edit("20000000", other["id"]), 422, "approved_supplier")
	x.fin.Do("PUT", x.fin.B(order), edit("20000000", o["supplier_id"]), &o)
	x.used("0", "22200000", "17800000")

	// Billing moves the money from reserved to spent.
	line = o["lines"].([]any)[0].(map[string]any)
	var bill obj
	x.fin.Do("POST", x.fin.B("/purchase-bills"), obj{"supplier_id": o["supplier_id"], "date": today(), "order_id": o["id"], "prices_include_tax": false, "transaction_code": "04", "ppn_creditable": false,
		"lines": []obj{{"line_type": "account", "account_id": line["account_id"], "order_line_id": line["id"], "description": "Mesin seal", "qty": "1", "unit_price": "20000000", "tax_ids": line["tax_ids"]}}}, &bill)
	x.used("22200000", "0", "17800000")
	want(t, x.owner, "POST", "/purchase-requests/"+v.ID.String()+"/undo", nil, 409, "order_in_use")
}

func TestOverBudgetAddsTheOwner(t *testing.T) {
	x := newTeam(t)
	x.budget("1000000")
	in := x.input("1880000", obj{"submit": false})
	delete(in, "submit")
	var p struct {
		Steps []struct {
			Kind string `json:"kind"`
		} `json:"steps"`
		Budget []impact `json:"budget"`
		Total  string   `json:"total"`
	}
	x.emp.Do("POST", x.emp.B("/purchase-requests/preview"), in, &p)
	if len(p.Steps) != 2 || p.Steps[1].Kind != "owner" || len(p.Budget) != 1 || !p.Budget[0].Over || p.Budget[0].Budget != nil {
		t.Fatalf("preview %+v", p)
	}
	v := x.submit("1880000")
	if v.kinds() != "head,owner" || !v.OverBudget {
		t.Fatalf("over budget: %+v", v)
	}
	x.used("0", "1880000", "-880000")
	v = x.act(x.head, v, "approve", "")
	if v.Status != "waiting" {
		t.Fatalf("the owner still has to decide: %+v", v)
	}
	v = x.act(x.owner, v, "reject", "Tunda dulu")
	if v.Status != "rejected" || len(v.Budget) != 0 {
		t.Fatalf("rejected %+v", v)
	}
	x.used("0", "0", "1000000")

	// The rule can be switched off; the rest of the settings stay.
	want(t, x.owner, "PUT", "/approval-settings", obj{"over_budget_owner": false}, 200, `"receipt_required_over":"50000"`)
	if v = x.submit("1880000"); v.kinds() != "head" || !v.OverBudget {
		t.Fatalf("switched off: %+v", v)
	}
	// Reimbursements share the budget and the rule.
	x.owner.Do("PUT", x.owner.B("/approval-settings"), obj{"over_budget_owner": true}, nil)
	want(t, x.emp, "POST", "/reimbursements/preview", obj{"department_id": x.dept, "lines": []obj{{"category_id": x.cat["Pemeliharaan"], "amount": "10000"}}}, 200, `{"kind":"owner"`)
	want(t, x.emp, "POST", "/reimbursements/preview", obj{"department_id": x.dept, "lines": []obj{{"category_id": x.cat["Pemasaran"], "amount": "10000"}}}, 200, `"budget":[]`)
	want(t, x.emp, "POST", "/reimbursements", obj{"title": "Servis", "department_id": x.dept, "submit": true, "lines": []obj{
		{"date": today(), "category_id": x.cat["Pemeliharaan"], "description": "Oli", "amount": "20000", "no_receipt_reason": "Hilang"}}}, 201, `"over_budget":true`)
	x.used("0", "1900000", "-900000")
}

func TestReturnUndoAndDirectExpense(t *testing.T) {
	x := newTeam(t)
	x.budget("5000000")
	v := x.submit("2000000")
	number := v.Number
	v = x.act(x.head, v, "return", "Lampirkan penawaran")
	want(t, x.head, "PUT", "/purchase-requests/"+v.ID.String(), x.input("1"), 404, "")
	x.emp.Do("PUT", x.emp.B("/purchase-requests/"+v.ID.String()), x.input("2500000"), &v)
	if v.Status != "waiting" || v.Number != number {
		t.Fatalf("sent again: %+v", v)
	}
	want(t, x.emp, "PUT", "/purchase-requests/"+v.ID.String(), x.input("1"), 409, "not_editable")
	v = x.act(x.head, v, "approve", "")
	if v.Status != "approved" || !v.Can["undo"] {
		t.Fatalf("approved %+v", v)
	}
	if v.Order == nil || v.Order.ID != nil {
		t.Fatalf("a head without purchases sees the order's status only: %+v", v.Order)
	}
	want(t, x.other, "POST", "/purchase-requests/"+v.ID.String()+"/undo", nil, 404, "")
	want(t, x.emp, "POST", "/purchase-requests/"+v.ID.String()+"/undo", nil, 403, "")
	v = x.act(x.head, v, "undo", "")
	if v.Status != "waiting" || v.Order != nil {
		t.Fatalf("undone %+v", v)
	}
	want(t, x.fin, "GET", "/purchase-orders", nil, 200, "[]")
	v = x.act(x.head, v, "approve", "")
	x.fin.Do("GET", x.fin.B("/purchase-requests/"+v.ID.String()), nil, &v)
	var o obj
	x.fin.Do("GET", x.fin.B("/purchase-orders/"+v.Order.ID.String()), nil, &o)
	if o["number"] != number {
		t.Fatalf("number %v, want %s", o["number"], number)
	}
	x.used("0", "2500000", "2500000")
	x.fin.Do("POST", x.fin.B("/purchase-orders/"+v.Order.ID.String()+"/void"), nil, nil)
	x.used("0", "0", "5000000")
	want(t, x.owner, "POST", "/purchase-requests/"+v.ID.String()+"/undo", nil, 409, "order_in_use")

	// The next direct order doesn't collide with the request's number.
	x.fin.Do("POST", x.fin.B("/purchase-orders"), obj{"supplier_id": o["supplier_id"], "date": today(), "request_id": v.ID, "approved_total": "1", "number": "PO/X",
		"lines": []obj{{"description": "Langsung", "qty": "1", "unit_price": "10"}}}, &o)
	if o["number"] == number || o["number"] == "PO/X" || o["request_id"] != nil {
		t.Fatalf("direct order %+v", o)
	}

	p := x.fin.Deps.Pool
	bank, acct := testutil.Account(t, p, x.fin.BusinessID, "1-1101"), testutil.Account(t, p, x.fin.BusinessID, "6-1009")
	exp := obj{"date": today(), "pay_from_account_id": bank, "department_id": x.dept, "lines": []obj{{"account_id": acct, "description": "Servis AC", "amount": "300000"}}}
	x.fin.Do("POST", x.fin.B("/expenses"), exp, &o)
	x.used("300000", "0", "4700000")
	delete(exp, "department_id")
	x.fin.Do("PUT", x.fin.B("/expenses/"+o["id"].(string)), exp, nil)
	x.used("0", "0", "5000000")
	exp["department_id"] = uuid.New()
	want(t, x.fin, "POST", "/expenses", exp, 422, "not_found")
}

func TestCreditablePPNIsNotACost(t *testing.T) {
	x := newTeam(t)
	if _, err := x.owner.Deps.Pool.Exec(context.Background(), `UPDATE businesses SET is_pkp = true WHERE id = $1`, x.owner.BusinessID); err != nil {
		t.Fatal(err)
	}
	x.budget("1000000")
	v := x.submit("1110000", obj{"ppn": "included"})
	if v.OverBudget || !same(v.Total, "1110000") {
		t.Fatalf("%+v", v)
	}
	x.used("0", "1000000", "0")
	v = x.act(x.head, v, "approve", "")
	x.used("0", "1000000", "0")
}

func TestDraftsAndRequiredFields(t *testing.T) {
	x := newTeam(t)
	var v view
	x.emp.Do("POST", x.emp.B("/purchase-requests"), obj{"lines": []obj{{"description": "Kursi"}}}, &v)
	if v.Status != "draft" || v.Number != "" {
		t.Fatalf("draft %+v", v)
	}
	id := "/purchase-requests/" + v.ID.String()
	want(t, x.owner, "GET", id, nil, 404, "")
	for _, code := range []string{`"supplier_id":"required"`, `"reason":"required"`, `"department_id":"required"`, `"lines.0.category_id":"required"`, `"lines.0.qty":"must_be_positive"`, `"lines.0.unit_price":"must_be_positive"`} {
		want(t, x.emp, "PUT", id, obj{"submit": true, "lines": []obj{{"description": "Kursi"}}}, 422, code)
	}
	want(t, x.emp, "PUT", id, x.input("10", obj{"needed_by": "2020-01-01"}), 422, `"needed_by":"in_past"`)
	want(t, x.emp, "PUT", id, x.input("10", obj{"supplier_id": uuid.New()}), 422, `"supplier_id":"not_found"`)
	want(t, x.emp, "PUT", id, x.input("10", obj{"attachment_ids": []uuid.UUID{uuid.New()}}), 422, "file_not_found")
	want(t, x.emp, "PUT", id, x.input("99999999999999999999"), 422, `"lines.0.unit_price":"invalid"`)
	want(t, x.other, "DELETE", id, nil, 404, "")
	want(t, x.emp, "DELETE", id, nil, 200, "")
	v = x.submit("10")
	x.emp.Do("POST", x.emp.B("/purchase-requests/"+v.ID.String()+"/withdraw"), nil, &v)
	want(t, x.emp, "DELETE", "/purchase-requests/"+v.ID.String(), nil, 409, "not_deletable")
}

func TestFilesFollowTheRequest(t *testing.T) {
	x := newTeam(t)
	ctx, p := context.Background(), x.emp.Deps.Pool
	var file uuid.UUID
	if err := p.QueryRow(ctx, `INSERT INTO attachments (business_id, object_key, file_name, content_type, size_bytes, entity, uploaded_by)
		VALUES ($1, $2, 'penawaran.pdf', 'application/pdf', 10, 'purchase_request', $3) RETURNING id`, x.emp.BusinessID, "test/"+uuid.NewString(), x.empID).Scan(&file); err != nil {
		t.Fatal(err)
	}
	v := x.submit("10", obj{"attachment_ids": []uuid.UUID{file}})
	if len(v.Files) != 1 {
		t.Fatalf("files %+v", v.Files)
	}
	list := "/attachments?entity=purchase_request&entity_id=" + v.ID.String()
	want(t, x.head, "GET", list, nil, 200, "penawaran.pdf")
	want(t, x.other, "GET", list, nil, 404, "")
	want(t, x.emp, "DELETE", "/attachments/"+file.String(), nil, 409, "not_editable")
}

func TestOwnerAloneAndBudgetMonths(t *testing.T) {
	c := apitest.New(t)
	var opt struct {
		Categories []struct {
			ID uuid.UUID `json:"id"`
		} `json:"categories"`
	}
	c.Do("GET", c.B("/purchase-requests/options"), nil, &opt)
	var v view
	c.Do("POST", c.B("/purchase-requests"), obj{"supplier_name": "Toko A", "reason": "Stok habis", "submit": true, "lines": []obj{
		{"description": "Kertas", "category_id": opt.Categories[0].ID, "qty": "2", "unit_price": "50000"}}}, &v)
	if v.Status != "approved" || v.Order == nil || len(v.Steps) != 0 || v.Lines[0].Account == "" {
		t.Fatalf("nobody to ask: %+v", v)
	}
	var ds []struct {
		ID uuid.UUID `json:"id"`
	}
	c.Do("POST", c.B("/departments"), obj{"name": "Toko"}, &ds)
	set := func(month string, amount any) {
		c.Do("PUT", c.B("/budgets"), obj{"month": month, "items": []obj{{"department_id": ds[0].ID, "category_id": opt.Categories[0].ID, "amount": amount}}}, nil)
	}
	amount := func(month string) string {
		var r report
		c.Do("GET", c.B("/budgets?month="+month), nil, &r)
		if len(r.Departments) != 1 || r.Departments[0].Budget == nil {
			return "none"
		}
		return trim(*r.Departments[0].Budget)
	}
	set("2026-02", "100")
	set("2026-05", "300")
	set("2026-07", nil)
	got := []string{amount("2026-01"), amount("2026-02"), amount("2026-04"), amount("2026-06"), amount("2026-08")}
	if strings.Join(got, " ") != "none 100 100 300 none" {
		t.Errorf("a budget counts until it is changed: %v", got)
	}
	want(t, c, "GET", "/budgets?month=2026-13", nil, 422, "month")
	want(t, c, "PUT", "/budgets", obj{"month": "2026-02", "items": []obj{{"department_id": uuid.New(), "category_id": opt.Categories[0].ID, "amount": "1"}}}, 422, "not_found")
}

func TestRemindersOncePerStep(t *testing.T) {
	x := newTeam(t)
	ctx, d := context.Background(), *x.owner.Deps
	jc, err := jobs.NewInserter(d.Pool, d.Log)
	if err != nil {
		t.Fatal(err)
	}
	d.Jobs = jc
	reminders := func() []email.Message {
		t.Helper()
		rows, err := d.Pool.Query(ctx, `SELECT args->'message' FROM river_job WHERE kind = 'send_email' AND args->'message'->>'MessageID' LIKE 'approvals_overdue-%'
			AND args->'message'->>'Text' LIKE '%' || $1 || '%'`, x.owner.BusinessID.String())
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[email.Message])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	v, w := x.submit("1000000"), x.submit("2000000")
	remind := func(after time.Duration) {
		t.Helper()
		if err := approvals.Remind(ctx, &d, time.Now().Add(after)); err != nil {
			t.Fatal(err)
		}
	}
	remind(47 * time.Hour)
	if sent := reminders(); len(sent) != 0 {
		t.Fatalf("too early: %+v", sent)
	}
	want(t, x.head, "GET", "/actions", nil, 200, `[]`)
	if _, err := d.Pool.Exec(ctx, `UPDATE approval_steps SET waiting_since = now() - interval '49 hours' WHERE business_id = $1`, x.owner.BusinessID); err != nil {
		t.Fatal(err)
	}
	remind(0)
	remind(0)
	if sent := reminders(); len(sent) != 1 || !strings.Contains(sent[0].Text, v.Number) || !strings.Contains(sent[0].Text, w.Number) || !strings.Contains(sent[0].Subject, "2") {
		t.Fatalf("one email with both: %+v", sent)
	}
	want(t, x.head, "GET", "/actions", nil, 200, "approvals_overdue")
	if _, b := x.fin.Raw("GET", x.fin.B("/actions"), nil); strings.Contains(string(b), "approvals_overdue") {
		t.Error("only the approver is reminded")
	}
	x.owner.Do("PUT", x.owner.B("/approval-settings"), obj{"remind_approvers": false}, nil)
	x.submit("3000000")
	remind(72 * time.Hour)
	if len(reminders()) != 1 {
		t.Fatal("reminders are switched off")
	}
}

func TestSettingsKeepWhatIsLeftOut(t *testing.T) {
	x := newTeam(t)
	var s struct {
		Purchase []json.RawMessage `json:"purchase_tiers"`
		Remind   bool              `json:"remind_approvers"`
	}
	x.owner.Do("PUT", x.owner.B("/approval-settings"), obj{"purchase_tiers": []obj{{"up_to": nil, "steps": []string{"owner"}}}}, &s)
	x.owner.Do("PUT", x.owner.B("/approval-settings"), obj{"reimbursement_tiers": []obj{{"up_to": nil, "steps": []string{"head"}}}, "receipt_required_over": "1"}, &s)
	if len(s.Purchase) != 1 || !s.Remind {
		t.Fatalf("%+v", s)
	}
	want(t, x.owner, "PUT", "/approval-settings", obj{"purchase_tiers": []obj{}}, 422, "purchase_tiers")
	if v := x.submit("10"); v.kinds() != "owner" {
		t.Fatalf("steps %s", v.kinds())
	}
}

func TestEmailsRenderInBothLanguages(t *testing.T) {
	for _, k := range []string{"purchase_request_waiting", "purchase_request_approved", "purchase_request_returned", "purchase_request_rejected", "approvals_overdue"} {
		for _, l := range []string{"id", "en"} {
			m, err := email.Render(k, l, approvals.Mail{Name: "Sari", Title: "<b>Mesin</b>", Number: "PO/1", Amount: "10", Note: "Catatan", URL: "https://example.test/x",
				Items: []approvals.MailItem{{Name: "Sari", Title: "<b>Mesin</b>", Number: "PO/1", Amount: "10"}}}, "")
			if err != nil || strings.Contains(m.HTML, "<b>Mesin</b>") || !strings.Contains(m.Text, "https://example.test/x") || m.Subject == "" {
				t.Errorf("%s %s: %v %+v", k, l, err, m)
			}
		}
	}
}

func TestAgentTools(t *testing.T) {
	x := newTeam(t)
	ctx, d := context.Background(), x.owner.Deps
	tools := map[string]app.MCPTool{}
	for _, m := range app.MCPTools() {
		tools[m.Name] = m
		for _, verb := range []string{"approve", "reject", "submit"} {
			if strings.Contains(m.Name, verb) {
				t.Errorf("%s: agents must not decide on requests", m.Name)
			}
		}
	}
	b, err := tenancy.Load(ctx, d.Pool, x.emp.BusinessID, x.empID)
	if err != nil {
		t.Fatal(err)
	}
	b.Agent = "Uji"
	ctx = tenancy.With(ctx, b)
	call := func(name string, args any) (string, error) {
		raw, _ := json.Marshal(args)
		res, err := tools[name].Call(ctx, d, raw)
		out, _ := json.Marshal(res)
		return string(out), err
	}
	in := obj{"supplier": "Toko Baru", "reason": "Stok habis", "needed_by": "2099-01-02", "lines": []obj{{"description": "Kertas", "category": "perlengkapan", "qty": "2", "unit_price": "50000"}}}
	out, err := call("create_purchase_request", in)
	if err != nil || !strings.Contains(out, `"status":"draft"`) || !strings.Contains(out, `"needed_by":"2099-01-02`) || !strings.Contains(out, x.dept.String()) {
		t.Fatalf("%v %s", err, out)
	}
	in["lines"] = []obj{{"description": "Kertas", "category": "Kantor", "qty": "2", "unit_price": "x"}}
	if _, err := call("create_purchase_request", in); err == nil {
		t.Error("an unknown category is refused")
	}
	v := x.submit("10")
	if out, err := call("get_purchase_request", obj{"number": v.Number}); err != nil || !strings.Contains(out, v.ID.String()) {
		t.Errorf("%v %s", err, out)
	}
	if out, err := call("list_purchase_requests", obj{"status": "waiting"}); err != nil || !strings.Contains(out, v.Number) || strings.Contains(out, "Kertas") {
		t.Errorf("%v %s", err, out)
	}
	if _, err := call("list_reimbursements", obj{"scope": "all"}); err == nil {
		t.Error("an employee's agent can't list everyone's")
	}
	if out, err := call("list_reimbursements", obj{}); err != nil || out != `{"reimbursements":[]}` {
		t.Errorf("%v %s", err, out)
	}
	if _, err := call("get_budget", obj{}); err == nil {
		t.Error("an employee's agent can't see budgets")
	}
}
