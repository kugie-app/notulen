package plans_test

import (
	"context"
	"testing"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestLimits(t *testing.T) {
	cfg := &config.Config{FreeStorageBytes: 1, ProStorageBytes: 2}
	past := time.Now().AddDate(0, 0, -2)
	future := time.Now().AddDate(0, 0, 10)
	cases := []struct {
		b     tenancy.Business
		write bool
	}{
		{tenancy.Business{Plan: "free"}, false},
		{tenancy.Business{Plan: "pro"}, true},
		{tenancy.Business{Plan: "pro", PlanUntil: &future}, true},
		{tenancy.Business{Plan: "pro", PlanUntil: &past}, false}, // expired Pro is Free
	}
	for i, c := range cases {
		l := plans.For(cfg, c.b)
		if l.MCPWrite != c.write || l.WhiteLabel != c.write || l.SenderDomain != c.write || (l.StorageBytes == 2) != c.write {
			t.Fatalf("case %d: %+v", i, l)
		}
	}
}

func TestExpiryDowngradesAndReminds(t *testing.T) {
	pool := testutil.DB(t)
	ctx := context.Background()
	_, expired := testutil.Business(t, pool)
	_, ending := testutil.Business(t, pool)
	_, later := testutil.Business(t, pool)
	now := time.Now()
	today := plans.Today(now)
	set := func(id any, until time.Time) {
		if _, err := pool.Exec(ctx, `UPDATE businesses SET plan = 'pro', plan_until = $2 WHERE id = $1`, id, until); err != nil {
			t.Fatal(err)
		}
	}
	set(expired.ID, today.AddDate(0, 0, -1))
	set(ending.ID, today.AddDate(0, 0, plans.ReminderLead))
	set(later.ID, today.AddDate(0, 0, 30))
	d := &app.Deps{Pool: pool, Log: testutil.Logger(), Cfg: &config.Config{AppBaseURL: "http://app.test"}}
	if _, _, err := plans.RunExpiry(ctx, d, now); err != nil {
		t.Fatal(err)
	}
	plan := func(id any) (p string, reminded bool) {
		if err := pool.QueryRow(ctx, `SELECT plan, plan_reminder_for IS NOT NULL FROM businesses WHERE id = $1`, id).Scan(&p, &reminded); err != nil {
			t.Fatal(err)
		}
		return
	}
	if p, _ := plan(expired.ID); p != "free" {
		t.Fatalf("expired plan not downgraded: %s", p)
	}
	if p, r := plan(ending.ID); p != "pro" || !r {
		t.Fatalf("ending plan: %s reminded=%v", p, r)
	}
	if p, r := plan(later.ID); p != "pro" || r {
		t.Fatalf("later plan: %s reminded=%v", p, r)
	}
	var audits int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE business_id = $1 AND entity = 'plan' AND actor_type = 'system'`, expired.ID).Scan(&audits)
	if audits != 1 {
		t.Fatalf("downgrade audit rows: %d", audits)
	}
	// A second run the same day doesn't remind again.
	if _, err := pool.Exec(ctx, `UPDATE businesses SET plan_reminder_for = plan_until WHERE id = $1`, ending.ID); err != nil {
		t.Fatal(err)
	}
	_, reminded, err := plans.RunExpiry(ctx, d, now)
	if err != nil {
		t.Fatal(err)
	}
	var stillDue int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM businesses WHERE id = $1 AND plan_reminder_for IS DISTINCT FROM plan_until`, ending.ID).Scan(&stillDue)
	if stillDue != 0 {
		t.Fatalf("reminder state: %d (reminded %d)", stillDue, reminded)
	}
}

// An expired Pro is Free for every check right away, before the job runs.
func TestExpiredProIsFreeInAPI(t *testing.T) {
	c := apitest.New(t)
	if _, err := c.Deps.Pool.Exec(context.Background(), `UPDATE businesses SET plan = 'pro', plan_until = current_date - 3 WHERE id = $1`, c.BusinessID); err != nil {
		t.Fatal(err)
	}
	var p struct {
		IsPro  bool `json:"is_pro"`
		Limits plans.Limits
	}
	c.Do("GET", c.B("/"), nil, &p)
	if p.IsPro || p.Limits.Plan != "free" || p.Limits.MCPWrite {
		t.Fatalf("expired pro profile: %+v", p)
	}
	if status, _ := c.Raw("PUT", c.B("/branding"), map[string]string{"sender_email": "tagihan@usaha.id"}); status != 402 {
		t.Fatalf("branding on expired pro: %d", status)
	}
}

func TestAdminUsageAndSenderDomain(t *testing.T) {
	c := apitest.New(t)
	ctx := context.Background()
	var ownerEmail string
	if err := c.Deps.Pool.QueryRow(ctx, `SELECT u.email FROM users u JOIN memberships m ON m.user_id = u.id WHERE m.business_id = $1`, c.BusinessID).Scan(&ownerEmail); err != nil {
		t.Fatal(err)
	}
	c.Deps.Cfg.AdminEmails = []string{ownerEmail}
	if _, err := c.Deps.Pool.Exec(ctx, `INSERT INTO email_log (business_id, kind, to_addresses, subject) VALUES ($1, 'invoice', '{a@example.test}', 'x')`, c.BusinessID); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	c.Do("GET", "/api/v1/admin/businesses", nil, &rows)
	var mine map[string]any
	for _, r := range rows {
		if r["id"] == c.BusinessID.String() {
			mine = r
		}
	}
	if mine == nil || mine["emails_today"] != float64(1) || mine["emails_this_month"] != float64(1) || mine["members"] != float64(1) || mine["last_activity"] == nil {
		t.Fatalf("admin usage: %v", mine)
	}
	c.Do("PUT", "/api/v1/admin/businesses/"+c.BusinessID.String()+"/plan", map[string]any{"plan": "pro"}, nil)
	c.Do("PUT", c.B("/branding"), map[string]string{"sender_email": "Tagihan@Usaha.id"}, nil)
	var b struct {
		SenderEmail string `json:"sender_email"`
		Verified    bool   `json:"sender_domain_verified"`
	}
	c.Do("PUT", "/api/v1/admin/businesses/"+c.BusinessID.String()+"/sender-domain", map[string]any{"verified": true}, &b)
	if b.SenderEmail != "tagihan@usaha.id" || !b.Verified {
		t.Fatalf("sender domain: %+v", b)
	}
	// Changing the address clears verification.
	c.Do("PUT", c.B("/branding"), map[string]string{"sender_email": "lain@usaha.id"}, &b)
	if b.Verified {
		t.Fatal("verification survived a sender change")
	}
}
