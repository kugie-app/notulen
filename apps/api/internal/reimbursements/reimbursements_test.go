package reimbursements_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/reimbursements"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type obj = map[string]any

type view struct {
	ID     uuid.UUID `json:"id"`
	Number string    `json:"number"`
	Status string    `json:"status"`
	Total  string    `json:"total"`
	Lines  []struct {
		ID        uuid.UUID `json:"id"`
		AccountID string    `json:"account_id"`
		Duplicate *struct {
			ID     *uuid.UUID `json:"id"`
			Number string     `json:"number"`
		} `json:"duplicate"`
	} `json:"lines"`
	Steps []struct {
		ID        uuid.UUID `json:"id"`
		Round     int       `json:"round"`
		Kind      string    `json:"kind"`
		Status    string    `json:"status"`
		Approvers []string  `json:"approvers"`
	} `json:"steps"`
	Journal []obj `json:"journal"`
	Payment *struct {
		ID            uuid.UUID `json:"id"`
		Amount        string    `json:"amount"`
		PayoutAccount string    `json:"payout_account"`
	} `json:"payment"`
	Payout struct {
		Account string `json:"account"`
	} `json:"payout"`
	Can map[string]bool `json:"can"`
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

// team is a business with a department head, finance, an owner and two employees.
type team struct {
	t                            *testing.T
	owner, head, fin, emp, other *apitest.Client
	headID, empID                uuid.UUID
	dept                         uuid.UUID
	cat                          map[string]uuid.UUID
}

func newTeam(t *testing.T) *team {
	t.Helper()
	x := &team{t: t, owner: apitest.New(t), cat: map[string]uuid.UUID{}}
	x.head, x.headID = x.owner.Join("employee", "Kepala")
	x.fin, _ = x.owner.Join("accountant", "Keuangan")
	x.emp, x.empID = x.owner.Join("employee", "Karyawan")
	x.other, _ = x.owner.Join("employee", "Rekan")
	var ds []struct {
		ID uuid.UUID `json:"id"`
	}
	x.owner.Do("POST", x.owner.B("/departments"), obj{"name": "Operasional", "head_user_id": x.headID, "member_ids": []uuid.UUID{x.empID}}, &ds)
	x.dept = ds[0].ID
	var opt struct {
		Categories []struct {
			ID   uuid.UUID
			Name string
		} `json:"categories"`
		DepartmentID *uuid.UUID `json:"department_id"`
	}
	x.emp.Do("GET", x.emp.B("/reimbursements/options"), nil, &opt)
	if len(opt.Categories) != 6 || opt.DepartmentID == nil || *opt.DepartmentID != x.dept {
		t.Fatalf("options %+v", opt)
	}
	for _, c := range opt.Categories {
		x.cat[c.Name] = c.ID
	}
	return x
}

func today() string { return time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02") }

// receipt records an uploaded file without touching storage.
func (x *team) receipt(c *apitest.Client, user uuid.UUID, sum string) uuid.UUID {
	x.t.Helper()
	var id uuid.UUID
	if err := c.Deps.Pool.QueryRow(context.Background(), `INSERT INTO attachments (business_id, object_key, file_name, content_type, size_bytes, entity, uploaded_by, sha256)
		VALUES ($1, $2, 'struk.jpg', 'image/jpeg', 10, 'reimbursement', $3, $4) RETURNING id`, c.BusinessID, "test/"+uuid.NewString(), user, sum).Scan(&id); err != nil {
		x.t.Fatal(err)
	}
	return id
}

func (x *team) input(amount string, submit bool) obj {
	return obj{"title": "Kunjungan klien", "department_id": x.dept, "submit": submit, "lines": []obj{
		{"date": today(), "category_id": x.cat["Transportasi"], "description": "Taksi", "amount": amount, "attachment_id": x.receipt(x.emp, x.empID, "")}}}
}

func (x *team) submit(amount string) view {
	x.t.Helper()
	var v view
	x.emp.Do("POST", x.emp.B("/reimbursements"), x.input(amount, true), &v)
	return v
}

func (x *team) act(c *apitest.Client, v view, what, note string) view {
	x.t.Helper()
	var out view
	c.Do("POST", c.B("/reimbursements/"+v.ID.String()+"/"+what), obj{"step_id": v.waiting(), "note": note}, &out)
	return out
}

func (x *team) approved(amount string) view {
	return x.act(x.head, x.submit(amount), "approve", "")
}

func (x *team) balance(code string) string {
	x.t.Helper()
	p := x.owner.Deps.Pool
	return testutil.Balance(x.t, p, x.owner.BusinessID, testutil.Account(x.t, p, x.owner.BusinessID, code))
}

func want(t *testing.T, c *apitest.Client, method, path string, body any, status int, code string) {
	t.Helper()
	st, b := c.Raw(method, c.B(path), body)
	if st != status || !strings.Contains(string(b), code) {
		t.Errorf("%s %s: got %d %s, want %d %s", method, path, st, b, status, code)
	}
}

func isZero(s string) bool { return strings.Trim(s, "0.-") == "" }

func TestThreeStepsThenJournalThenPayment(t *testing.T) {
	x := newTeam(t)
	want(t, x.emp, "GET", "/reimbursements/route?total=6000000&department_id="+x.dept.String(), nil, 200, `[{"kind":"head","approvers":["Kepala"]},{"kind":"finance","approvers":["Keuangan"]},{"kind":"owner","approvers":["Tester"]}]`)
	v := x.submit("6000000")
	if v.Status != "waiting" || !strings.HasPrefix(v.Number, "RMB/") || v.kinds() != "head,finance,owner" {
		t.Fatalf("submitted %+v", v)
	}
	first := v
	v = x.act(x.head, v, "approve", "")
	want(t, x.head, "GET", "/reimbursements?scope=decided", nil, 200, v.Number)
	// The head's second click carries the old step and must not approve finance's.
	want(t, x.owner, "POST", "/reimbursements/"+v.ID.String()+"/approve", obj{"step_id": first.waiting()}, 409, "not_waiting")
	x.owner.Do("GET", x.owner.B("/reimbursements/"+v.ID.String()), nil, &v)
	v = x.act(x.fin, v, "approve", "")
	if !isZero(x.balance("6-1004")) || !isZero(x.balance("2-1401")) {
		t.Fatal("posted before the last approval")
	}
	v = x.act(x.owner, v, "approve", "")
	if v.Status != "approved" || len(v.Journal) != 2 {
		t.Fatalf("approved %+v", v)
	}
	if e, p := x.balance("6-1004"), x.balance("2-1401"); !strings.HasPrefix(e, "6000000") || !strings.Contains(p, "6000000") {
		t.Fatalf("expense %s payable %s", e, p)
	}

	// One payment covers both of the person's requests.
	x.emp.Do("PUT", x.emp.B("/reimbursements/payout"), obj{"bank": "Bank Contoh", "account": "123 456", "account_name": "Karyawan"}, nil)
	w := x.approved("250000")
	bank := testutil.Account(t, x.owner.Deps.Pool, x.owner.BusinessID, "1-1101")
	pay := obj{"date": today(), "account_id": bank, "reimbursement_ids": []uuid.UUID{v.ID, w.ID}}
	want(t, x.emp, "POST", "/reimbursement-payments", pay, 403, "")
	var paid struct {
		IDs []uuid.UUID `json:"payment_ids"`
	}
	x.fin.Do("POST", x.fin.B("/reimbursement-payments"), pay, &paid)
	if len(paid.IDs) != 1 {
		t.Fatalf("payments %v", paid.IDs)
	}
	want(t, x.fin, "POST", "/reimbursement-payments", pay, 409, "not_payable")
	if !isZero(x.balance("2-1401")) || !strings.Contains(x.balance("1-1101"), "6250000") {
		t.Fatalf("payable %s bank %s", x.balance("2-1401"), x.balance("1-1101"))
	}
	x.emp.Do("GET", x.emp.B("/reimbursements/"+v.ID.String()), nil, &v)
	if v.Status != "paid" || v.Payment == nil || v.Payment.PayoutAccount != "123 456" || len(v.Journal) != 0 {
		t.Fatalf("employee sees %+v", v)
	}
	want(t, x.owner, "POST", "/reimbursements/"+v.ID.String()+"/undo", nil, 409, "already_paid")
	want(t, x.fin, "POST", "/reimbursement-payments/"+paid.IDs[0].String()+"/void", nil, 200, "")
	want(t, x.fin, "POST", "/reimbursement-payments/"+paid.IDs[0].String()+"/void", nil, 409, "payment_void")
	if !isZero(x.balance("1-1101")) || !strings.Contains(x.balance("2-1401"), "6250000") {
		t.Fatalf("after void: bank %s payable %s", x.balance("1-1101"), x.balance("2-1401"))
	}
}

func TestReturnFixResubmitRejectAndUndo(t *testing.T) {
	x := newTeam(t)
	v := x.submit("200000")
	id := "/reimbursements/" + v.ID.String()
	want(t, x.head, "POST", id+"/return", obj{"step_id": v.waiting()}, 422, "note")
	number := v.Number
	v = x.act(x.head, v, "return", "Struk buram")
	if v.Status != "returned" {
		t.Fatalf("returned %+v", v)
	}
	var again view
	x.emp.Do("PUT", x.emp.B(id), x.input("300000", true), &again)
	if again.Status != "waiting" || again.Number != number || again.Steps[len(again.Steps)-1].Round != 2 || again.Total != "300000" {
		t.Fatalf("resubmitted %+v", again)
	}
	want(t, x.emp, "PUT", id, x.input("1", false), 409, "not_editable")
	v = x.act(x.head, again, "approve", "")
	if v.Status != "approved" || !v.Can["undo"] {
		t.Fatalf("approved %+v", v)
	}
	want(t, x.emp, "POST", id+"/undo", nil, 403, "")
	v = x.act(x.head, v, "undo", "")
	if v.Status != "waiting" || v.waiting() == uuid.Nil || !isZero(x.balance("6-1004")) || !isZero(x.balance("2-1401")) {
		t.Fatalf("undone %+v", v)
	}
	v = x.act(x.head, v, "reject", "Bukan urusan kerja")
	if v.Status != "rejected" {
		t.Fatalf("rejected %+v", v)
	}
	want(t, x.emp, "PUT", id, x.input("1", false), 409, "not_editable")

	// Withdraw before a decision, then it is a private draft again.
	w := x.submit("100000")
	wid := "/reimbursements/" + w.ID.String()
	want(t, x.head, "GET", wid, nil, 200, "")
	want(t, x.emp, "POST", wid+"/withdraw", nil, 200, "draft")
	want(t, x.head, "GET", wid, nil, 404, "")
	want(t, x.fin, "GET", wid, nil, 404, "")
	want(t, x.emp, "DELETE", wid, nil, 409, "not_deletable")
	want(t, x.emp, "POST", wid+"/submit", nil, 200, "waiting")
}

func TestEmployeesSeeOnlyTheirOwn(t *testing.T) {
	x := newTeam(t)
	v := x.submit("200000")
	id := "/reimbursements/" + v.ID.String()
	var file uuid.UUID
	if err := x.owner.Deps.Pool.QueryRow(context.Background(), `SELECT attachment_id FROM reimbursement_lines WHERE reimbursement_id = $1`, v.ID).Scan(&file); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{id, "/attachments/" + file.String() + "/download", "/attachments?entity=reimbursement&entity_id=" + v.ID.String()} {
		want(t, x.other, "GET", p, nil, 404, "")
	}
	want(t, x.other, "DELETE", "/attachments/"+file.String(), nil, 404, "")
	want(t, x.emp, "DELETE", "/attachments/"+file.String(), nil, 409, "not_editable")
	want(t, x.head, "GET", "/attachments?entity=reimbursement&entity_id="+v.ID.String(), nil, 200, file.String())
	for _, a := range []string{"approve", "return", "reject"} {
		want(t, x.other, "POST", id+"/"+a, obj{"step_id": v.waiting(), "note": "x"}, 404, "")
		want(t, x.emp, "POST", id+"/"+a, obj{"step_id": v.waiting(), "note": "x"}, 403, "")
	}
	want(t, x.fin, "POST", id+"/approve", obj{"step_id": v.waiting()}, 403, "") // not finance's step
	for _, p := range []string{"withdraw", "submit", "undo"} {
		want(t, x.other, "POST", id+"/"+p, nil, 404, "")
	}
	want(t, x.other, "GET", "/reimbursements?scope=all", nil, 403, "")
	want(t, x.other, "GET", "/reimbursements", nil, 200, "[]")
	want(t, x.other, "GET", "/reimbursements?scope=approvals", nil, 200, "[]")
	want(t, x.head, "GET", "/reimbursements?scope=approvals", nil, 200, v.Number)
	want(t, x.head, "GET", "/reimbursements/counts", nil, 200, `"approvals":1`)

	// Someone else's receipt can't be attached to my request to read it.
	in := x.input("60000", false)
	in["lines"].([]obj)[0]["attachment_id"] = file
	want(t, x.other, "POST", "/reimbursements", in, 422, "receipt_not_found")

	// The employee role reaches nothing else.
	for _, p := range []string{"/accounts", "/contacts", "/expenses", "/bills", "/invoices", "/members", "/approval-settings", "/departments", "/expense-categories", "/journals", "/audit"} {
		if st, b := x.emp.Raw("GET", x.emp.B(p), nil); st < 400 {
			t.Errorf("employee reads %s: %d %.80s", p, st, b)
		}
	}
	want(t, x.emp, "GET", "/actions", nil, 200, "")
	_, body := x.emp.Raw("GET", x.emp.B("/search?q=RMB"), nil)
	if strings.Contains(string(body), "RMB/") {
		t.Errorf("search leaks %s", body)
	}
}

func TestSubmitChecksReceipts(t *testing.T) {
	x := newTeam(t)
	line := func(over obj) obj {
		l := obj{"date": today(), "category_id": x.cat["Transportasi"], "description": "Parkir", "amount": "50000"}
		for k, v := range over {
			l[k] = v
		}
		return obj{"title": "Parkir", "department_id": x.dept, "submit": true, "lines": []obj{l}}
	}
	want(t, x.emp, "POST", "/reimbursements", line(obj{"amount": "50001", "no_receipt_reason": "hilang"}), 422, "receipt_required")
	want(t, x.emp, "POST", "/reimbursements", line(nil), 422, "no_receipt_reason")
	want(t, x.emp, "POST", "/reimbursements", line(obj{"date": "2999-01-01", "no_receipt_reason": "x"}), 422, "in_future")
	want(t, x.emp, "POST", "/reimbursements", line(obj{"amount": "0", "no_receipt_reason": "x"}), 422, "must_be_positive")
	want(t, x.emp, "POST", "/reimbursements", line(obj{"category_id": uuid.New(), "no_receipt_reason": "x"}), 422, "category_id")
	want(t, x.emp, "POST", "/reimbursements", line(obj{"no_receipt_reason": "Mesin parkir mati"}), 201, "waiting")
	want(t, x.emp, "POST", "/reimbursements", obj{"title": "Draf kosong", "lines": []obj{}}, 201, "draft")

	// The same file on two requests is pointed out to both people.
	send := func(c *apitest.Client, user uuid.UUID) view {
		var v view
		c.Do("POST", c.B("/reimbursements"), obj{"title": "Makan", "department_id": x.dept, "submit": true, "lines": []obj{
			{"date": today(), "category_id": x.cat["Makan dan hiburan"], "description": "Makan", "amount": "80000", "attachment_id": x.receipt(c, user, "abc")}}}, &v)
		return v
	}
	a, b := send(x.emp, x.empID), send(x.head, x.headID)
	if b.Lines[0].Duplicate == nil || b.Lines[0].Duplicate.Number != a.Number || b.Lines[0].Duplicate.ID != nil {
		t.Fatalf("duplicate %+v", b.Lines[0].Duplicate)
	}
	// The head's own request skips the head step and goes up to an owner.
	if b.kinds() != "owner" {
		t.Fatalf("head's own request: %s", b.kinds())
	}
}

func TestWhoApproves(t *testing.T) {
	x := newTeam(t)
	var solo view
	in := obj{"title": "Sendiri", "department_id": x.dept, "submit": true, "lines": []obj{
		{"date": today(), "category_id": x.cat["Transportasi"], "description": "Tol", "amount": "40000", "no_receipt_reason": "e-toll"}}}

	// Owner with a department head: the head approves.
	x.owner.Do("POST", x.owner.B("/reimbursements"), in, &solo)
	if solo.Status != "waiting" || solo.kinds() != "head" || solo.Can["decide"] {
		t.Fatalf("owner's request %+v", solo)
	}
	// Someone leaves: their waiting step falls to the owner.
	v := x.submit("200000")
	if _, err := x.owner.Deps.Pool.Exec(context.Background(), `DELETE FROM memberships WHERE business_id = $1 AND user_id = $2`, x.owner.BusinessID, x.headID); err != nil {
		t.Fatal(err)
	}
	x.owner.Do("GET", x.owner.B("/reimbursements/"+v.ID.String()), nil, &v)
	if len(v.Steps[0].Approvers) != 1 || v.Steps[0].Approvers[0] != "Tester" {
		t.Fatalf("approvers %+v", v.Steps)
	}
	if v = x.act(x.owner, v, "approve", ""); v.Status != "approved" {
		t.Fatalf("%+v", v)
	}

	// An owner alone in the business: nobody to ask, so it is approved and posted.
	one := apitest.New(t)
	var opt struct {
		Categories []struct{ ID uuid.UUID } `json:"categories"`
	}
	one.Do("GET", one.B("/reimbursements/options"), nil, &opt)
	delete(in, "department_id")
	in["lines"].([]obj)[0]["category_id"] = opt.Categories[0].ID
	one.Do("POST", one.B("/reimbursements"), in, &solo)
	if solo.Status != "approved" || len(solo.Journal) != 2 || !solo.Can["undo"] {
		t.Fatalf("solo %+v", solo)
	}
	one.Do("POST", one.B("/reimbursements/"+solo.ID.String()+"/undo"), nil, &solo)
	if solo.Status != "draft" || len(solo.Journal) != 0 {
		t.Fatalf("solo undone %+v", solo)
	}
}

func TestFinanceCorrectsAccounts(t *testing.T) {
	x := newTeam(t)
	v := x.approved("200000")
	x.fin.Do("GET", x.fin.B("/reimbursements/"+v.ID.String()), nil, &v)
	path := "/reimbursements/" + v.ID.String() + "/accounts"
	p, biz := x.owner.Deps.Pool, x.owner.BusinessID
	body := func(code string) obj {
		return obj{"lines": []obj{{"line_id": v.Lines[0].ID, "account_id": testutil.Account(t, p, biz, code)}}}
	}
	want(t, x.head, "PUT", path, body("6-1008"), 403, "")
	want(t, x.fin, "PUT", path, body("1-1101"), 422, "wrong_account_category")
	want(t, x.fin, "PUT", path, body("6-1008"), 200, "6-1008")
	if !isZero(x.balance("6-1004")) || !strings.HasPrefix(x.balance("6-1008"), "200000") {
		t.Fatalf("old %s new %s", x.balance("6-1004"), x.balance("6-1008"))
	}
}

func TestSettings(t *testing.T) {
	x := newTeam(t)
	tiers := func(ts ...obj) obj { return obj{"reimbursement_tiers": ts, "receipt_required_over": "100000"} }
	want(t, x.owner, "PUT", "/approval-settings", tiers(obj{"up_to": "100", "steps": []string{"head"}}), 422, "up_to")
	want(t, x.owner, "PUT", "/approval-settings", tiers(obj{"up_to": nil, "steps": []string{"owner", "head"}}), 422, "steps")
	want(t, x.owner, "PUT", "/approval-settings", tiers(obj{"up_to": "5", "steps": []string{"head"}}, obj{"up_to": "5", "steps": []string{"head"}}, obj{"steps": []string{"owner"}}), 422, "must_increase")
	want(t, x.fin, "PUT", "/approval-settings", tiers(obj{"steps": []string{"finance"}}), 403, "")
	want(t, x.owner, "PUT", "/approval-settings", tiers(obj{"steps": []string{"finance"}}), 200, "100000")
	if v := x.submit("9000000"); v.kinds() != "finance" {
		t.Fatalf("custom rule: %s", v.kinds())
	}
	want(t, x.owner, "POST", "/departments", obj{"name": "operasional"}, 422, "taken")
	want(t, x.owner, "POST", "/departments", obj{"name": "Lain", "head_user_id": uuid.New()}, 422, "not_found")
	want(t, x.owner, "DELETE", "/departments/"+x.dept.String(), nil, 200, "")
	acct := testutil.Account(t, x.owner.Deps.Pool, x.owner.BusinessID, "6-1005")
	want(t, x.owner, "POST", "/expense-categories", obj{"name": "Alat tulis", "account_id": acct}, 200, "Alat tulis")
	want(t, x.owner, "DELETE", "/expense-categories/"+x.cat["Lainnya"].String(), nil, 200, "")
}

// Businesses from before this feature get the account on first use, once.
func TestSetupForOlderBusiness(t *testing.T) {
	c := apitest.New(t)
	ctx, p := context.Background(), c.Deps.Pool
	for _, q := range []string{`DELETE FROM expense_categories WHERE business_id = $1`, `DELETE FROM account_mappings WHERE business_id = $1 AND key = 'employee_payable'`,
		`UPDATE accounts SET name = 'Dipakai sendiri' WHERE business_id = $1 AND code = '2-1401'`} {
		if _, err := p.Exec(ctx, q, c.BusinessID); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		c.Do("GET", c.B("/reimbursements/options"), nil, nil)
	}
	var code string
	var cats, accts int
	if err := p.QueryRow(ctx, `SELECT (SELECT a.code FROM account_mappings m JOIN accounts a ON a.id = m.account_id WHERE m.business_id = $1 AND m.key = 'employee_payable'),
		(SELECT count(*) FROM expense_categories WHERE business_id = $1), (SELECT count(*) FROM accounts WHERE business_id = $1 AND code LIKE '2-14__' AND name LIKE 'Utang Reimburse%')`, c.BusinessID).Scan(&code, &cats, &accts); err != nil {
		t.Fatal(err)
	}
	if code != "2-1402" || cats != 6 || accts != 1 {
		t.Fatalf("code %s categories %d accounts %d", code, cats, accts)
	}
}

func TestLockedPeriodBlocksApproval(t *testing.T) {
	x := newTeam(t)
	v := x.submit("200000")
	if _, err := x.owner.Deps.Pool.Exec(context.Background(), `UPDATE businesses SET lock_date = $2 WHERE id = $1`, x.owner.BusinessID, today()); err != nil {
		t.Fatal(err)
	}
	st, b := x.head.Raw("POST", x.head.B("/reimbursements/"+v.ID.String()+"/approve"), obj{"step_id": v.waiting()})
	if st < 400 {
		t.Fatalf("approved in a locked period: %d %s", st, b)
	}
	x.emp.Do("GET", x.emp.B("/reimbursements/"+v.ID.String()), nil, &v)
	if v.Status != "waiting" {
		t.Fatalf("status %s", v.Status)
	}
}

func TestEmailsRender(t *testing.T) {
	data := struct{ Name, Title, Number, Amount, Business, Note, URL string }{"Karyawan", "Kunjungan", "RMB/1", "200.000", "Usaha", "<b>Buram</b>", "https://example.test/x"}
	for _, k := range []string{"waiting", "approved", "returned", "rejected", "paid"} {
		for _, l := range []string{"id", "en"} {
			m, err := email.Render(reimbursements.Source+"_"+k, l, data, "")
			if err != nil || m.Subject == "" || !strings.Contains(m.HTML, data.URL) || !strings.Contains(m.Text, data.URL) || strings.Contains(m.HTML, data.Note) {
				t.Errorf("%s %s: %v %+v", k, l, err, m)
			}
		}
	}
}
