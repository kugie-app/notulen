package portfolio_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

type row struct {
	BusinessID      uuid.UUID `json:"business_id"`
	Name            string
	Role            string
	CashBank        *money.D `json:"cash_bank"`
	Receivables     *money.D `json:"receivables"`
	Payables        *money.D `json:"payables"`
	OverdueInvoices *int     `json:"overdue_invoices"`
	OverdueBills    *int     `json:"overdue_bills"`
	OverdueCount    int      `json:"overdue_count"`
	OpenActions     int      `json:"open_actions"`
}

func accounts(c *apitest.Client, biz string) map[string]string {
	var list []struct{ ID, Code string }
	c.Do("GET", "/api/v1/businesses/"+biz+"/accounts", nil, &list)
	m := map[string]string{}
	for _, a := range list {
		m[a.Code] = a.ID
	}
	return m
}

func TestPortfolioFigures(t *testing.T) {
	c := apitest.New(t)
	first := c.BusinessID.String()
	var second struct{ ID string }
	c.Do("POST", "/api/v1/businesses", map[string]any{"name": "Klien Kedua"}, &second)

	// First business: 10 jt in the bank, an overdue invoice of 2 jt with 500 rb
	// paid, and a bill of 1,5 jt due in the future.
	a := accounts(c, first)
	b := "/api/v1/businesses/" + first
	c.Do("PUT", b+"/opening-balances", map[string]any{"date": "2026-01-01", "lines": []map[string]any{
		{"account_id": a["1-1101"], "debit": "10000000"}, {"account_id": a["3-1000"], "credit": "10000000"}}}, nil)
	var cust, sup, inv struct{ ID string }
	c.Do("POST", b+"/contacts", map[string]any{"name": "PT Pelanggan", "is_customer": true}, &cust)
	c.Do("POST", b+"/contacts", map[string]any{"name": "CV Pemasok", "is_supplier": true}, &sup)
	c.Do("POST", b+"/sales/invoices", map[string]any{"contact_id": cust.ID, "date": "2026-02-01", "due_date": "2026-03-01",
		"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": "2000000"}}}, &inv)
	c.Do("POST", b+"/sales/payments", map[string]any{"contact_id": cust.ID, "date": "2026-02-10", "account_id": a["1-1101"], "payment_method": "bank_transfer",
		"lines": []map[string]any{{"invoice_id": inv.ID, "amount": "500000"}}}, nil)
	c.Do("POST", b+"/purchase-bills", map[string]any{"supplier_id": sup.ID, "date": "2026-02-01", "due_date": "2099-01-01",
		"lines": []map[string]any{{"account_id": a["6-1001"], "description": "Sewa", "qty": "1", "unit_price": "1500000"}}}, nil)

	// In the second business the user's membership hides bank figures.
	if _, err := c.Deps.Pool.Exec(context.Background(), `UPDATE memberships SET role = 'accountant', permissions = '{"bank": []}' WHERE business_id = $1`, second.ID); err != nil {
		t.Fatal(err)
	}

	var out struct{ Businesses []row }
	c.Do("GET", "/api/v1/me/portfolio", nil, &out)
	if len(out.Businesses) != 2 {
		t.Fatalf("got %d businesses", len(out.Businesses))
	}
	by := map[string]row{}
	for _, r := range out.Businesses {
		by[r.BusinessID.String()] = r
	}
	r := by[first]
	eq := func(what string, got *money.D, want string) {
		t.Helper()
		if got == nil || !got.Equal(money.MustParse(want)) {
			t.Fatalf("%s = %v, want %s", what, got, want)
		}
	}
	eq("cash", r.CashBank, "10500000")
	eq("receivables", r.Receivables, "1500000")
	eq("payables", r.Payables, "1500000")
	if r.OverdueInvoices == nil || *r.OverdueInvoices != 1 || *r.OverdueBills != 0 || r.OverdueCount != 1 || r.Role != "owner" {
		t.Fatalf("first: %+v", r)
	}
	if r.OpenActions < 1 {
		t.Fatalf("open actions %d (an overdue receivable should show)", r.OpenActions)
	}
	s := by[second.ID]
	if s.Name != "Klien Kedua" || s.Role != "accountant" || s.CashBank != nil {
		t.Fatalf("second: %+v", s)
	}
	eq("second receivables", s.Receivables, "0")

	// Signed out: 401.
	c.Do("POST", "/api/v1/auth/sign-out", map[string]any{}, nil)
	if st, _ := c.Raw("GET", "/api/v1/me/portfolio", nil); st != 401 {
		t.Fatalf("signed out: %d", st)
	}
}

func TestBackdateLimit(t *testing.T) {
	c := apitest.New(t)
	ctx := context.Background()
	pool := c.Deps.Pool
	// A staff member with a 7-day backdate limit.
	staff := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, name) VALUES ($1, $2, 'Staf')`, staff, fmt.Sprintf("staf-%s@example.test", staff)); err != nil {
		t.Fatal(err)
	}
	var memberID string
	if err := pool.QueryRow(ctx, `INSERT INTO memberships (business_id, user_id, role) VALUES ($1, $2, 'accountant') RETURNING id`, c.BusinessID, staff).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	// Owner sets the limit through the member endpoint.
	var members []struct {
		ID                string
		BackdateLimitDays *int `json:"backdate_limit_days"`
	}
	c.Do("PATCH", c.B("/members/"+memberID), map[string]any{"role": "accountant", "backdate_limit_days": 7}, &members)
	found := false
	for _, m := range members {
		if m.ID == memberID {
			found = m.BackdateLimitDays != nil && *m.BackdateLimitDays == 7
		}
	}
	if !found {
		t.Fatalf("limit not listed: %+v", members)
	}
	if st, body := c.Raw("PATCH", c.B("/members/"+memberID), map[string]any{"role": "accountant", "backdate_limit_days": -1}); st != 422 {
		t.Fatalf("negative limit: %d %s", st, body)
	}
	if st, body := c.Raw("PATCH", c.B("/members/"+memberID), map[string]any{"role": "accountant", "permissions": map[string]any{"nope": []string{"view"}}}); st != 422 {
		t.Fatalf("unknown module: %d %s", st, body)
	}

	defer func(f func() time.Time) { tenancy.Now = f }(tenancy.Now)
	tenancy.Now = func() time.Time { return time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC) } // 19 Dec 03:00 WIB
	b, err := tenancy.Load(ctx, pool, c.BusinessID, staff)
	if err != nil {
		t.Fatal(err)
	}
	bctx := tenancy.With(ctx, b)
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	if err := tenancy.CheckLockDate(bctx, day("2026-12-12")); err != nil {
		t.Fatalf("7 days back (12 Dec) refused: %v", err)
	}
	err = tenancy.CheckLockDate(bctx, day("2026-12-11"))
	if he, ok := err.(*httpjson.Error); !ok || he.Code != "backdate_limit" {
		t.Fatalf("8 days back: %v", err)
	}
	// Through a real write: a manual journal by the staff member.
	a := accounts(c, c.BusinessID.String())
	lines := []ledger.JournalLineReq{{AccountID: uuid.MustParse(a["6-1001"]), Debit: money.MustParse("1000")}, {AccountID: uuid.MustParse(a["1-1001"]), Credit: money.MustParse("1000")}}
	post := func(d string) error {
		return dbx.WithTx(bctx, pool, func(tx pgx.Tx) error {
			_, err := ledger.PostManual(bctx, tx, day(d), "jurnal", lines)
			return err
		})
	}
	if err := post("2026-11-30"); err == nil {
		t.Fatal("old journal accepted")
	}
	if err := post("2026-12-18"); err != nil {
		t.Fatal(err)
	}
	// The owner has no limit.
	owner, err := tenancy.Load(ctx, pool, c.BusinessID, ownerID(t, c))
	if err != nil {
		t.Fatal(err)
	}
	if err := tenancy.CheckLockDate(tenancy.With(ctx, owner), day("2020-01-01")); err != nil {
		t.Fatalf("owner: %v", err)
	}
	// Clearing the limit.
	c.Do("PATCH", c.B("/members/"+memberID), map[string]any{"role": "accountant", "backdate_limit_days": nil}, nil)
	b, _ = tenancy.Load(ctx, pool, c.BusinessID, staff)
	if err := tenancy.CheckLockDate(tenancy.With(ctx, b), day("2020-01-01")); err != nil {
		t.Fatalf("after clearing: %v", err)
	}
}

func ownerID(t *testing.T, c *apitest.Client) uuid.UUID {
	var id uuid.UUID
	if err := c.Deps.Pool.QueryRow(context.Background(), `SELECT user_id FROM memberships WHERE business_id = $1 AND role = 'owner'`, c.BusinessID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
