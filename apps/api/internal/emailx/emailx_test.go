package emailx_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/emailx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func deps(t *testing.T) *app.Deps {
	pool := testutil.DB(t)
	if err := jobs.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	ins, err := jobs.NewInserter(pool, testutil.Logger())
	if err != nil {
		t.Fatal(err)
	}
	return &app.Deps{Pool: pool, Log: testutil.Logger(), Jobs: ins,
		Cfg: &config.Config{FreeStorageBytes: 1, ProStorageBytes: 2, InfobipFromNotificationsEmail: "halo@notifications.notulen.id"}}
}

func send(ctx context.Context, d *app.Deps, b tenancy.Business, to string) (uuid.UUID, error) {
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		id, err = emailx.SendCustomerEmail(ctx, tx, d, b, emailx.CustomerEmail{Kind: "invoice", Message: email.Message{
			To: []string{to}, Subject: "Faktur INV/2026/12/0001", HTML: "<p>hi</p>", Text: "hi"}})
		return err
	})
	return id, err
}

func TestDailyLimitBlocksCustomerEmailButNotAuthEmail(t *testing.T) {
	d := deps(t)
	ctx, b := testutil.Business(t, d.Pool)
	for i := range plans.EmailDailyFloor {
		if _, err := send(ctx, d, b, "klien@example.test"); err != nil {
			t.Fatalf("email %d: %v", i+1, err)
		}
	}
	_, err := send(ctx, d, b, "klien@example.test")
	var he *httpjson.Error
	if !errors.As(err, &he) || he.Status != 402 || he.Code != "email_limit_reached" {
		t.Fatalf("email %d: %v", plans.EmailDailyFloor+1, err)
	}
	var logged, queued int
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM email_log WHERE business_id = $1`, b.ID).Scan(&logged)
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'send_email' AND args->>'email_log_id' IN (SELECT id::text FROM email_log WHERE business_id = $1)`, b.ID).Scan(&queued)
	if logged != plans.EmailDailyFloor || queued != plans.EmailDailyFloor {
		t.Fatalf("logged %d queued %d", logged, queued)
	}
	// Account email still goes out and isn't counted.
	mid := "magic-" + uuid.NewString()
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		return d.SendEmail(ctx, tx, email.Message{Sender: email.SenderAuth, To: []string{"owner@example.test"}, Subject: "Masuk", Text: "x", MessageID: mid})
	})
	if err != nil {
		t.Fatal(err)
	}
	var authQueued int
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'send_email' AND args->'message'->>'MessageID' = $1`, mid).Scan(&authQueued)
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM email_log WHERE business_id = $1`, b.ID).Scan(&logged)
	if authQueued != 1 || logged != plans.EmailDailyFloor {
		t.Fatalf("auth email queued %d, customer emails logged %d", authQueued, logged)
	}
}

func TestProSenderDomainAndLogger(t *testing.T) {
	d := deps(t)
	ctx, b := testutil.Business(t, d.Pool)
	if _, err := d.Pool.Exec(ctx, `UPDATE businesses SET sender_email = 'tagihan@usaha.id' WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	from := func(id uuid.UUID) string {
		var f string
		_ = d.Pool.QueryRow(ctx, `SELECT from_address FROM email_log WHERE id = $1`, id).Scan(&f)
		return f
	}
	// Free, or Pro without a verified domain: Notulen's address.
	id, err := send(ctx, d, b, "a@example.test")
	if err != nil || from(id) != "halo@notifications.notulen.id" {
		t.Fatalf("free sender: %v %s", err, from(id))
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE businesses SET plan = 'pro', sender_domain_verified = true WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	b.Plan = "pro"
	id, err = send(ctx, d, b, "a@example.test")
	if err != nil || from(id) != "tagihan@usaha.id" {
		t.Fatalf("pro sender: %v %s", err, from(id))
	}
	var fromEmail string
	_ = d.Pool.QueryRow(ctx, `SELECT args->'message'->>'FromEmail' FROM river_job WHERE args->>'email_log_id' = $1`, id.String()).Scan(&fromEmail)
	if fromEmail != "tagihan@usaha.id" {
		t.Fatalf("queued From: %q", fromEmail)
	}
	if err := (emailx.Logger{Pool: d.Pool}).Sent(ctx, id.String(), "ib-123"); err != nil {
		t.Fatal(err)
	}
	var status, pid string
	_ = d.Pool.QueryRow(ctx, `SELECT status, provider_message_id FROM email_log WHERE id = $1`, id).Scan(&status, &pid)
	if status != "sent" || pid != "ib-123" {
		t.Fatalf("logger: %s %s", status, pid)
	}
}

func TestEmailLogEndpoints(t *testing.T) {
	c := apitest.New(t)
	var rows []any
	c.Do("GET", c.B("/email-log"), nil, &rows)
	if len(rows) != 0 {
		t.Fatalf("email log: %v", rows)
	}
	var u emailx.Usage
	c.Do("GET", c.B("/email-usage"), nil, &u)
	if u.DailyCap != plans.EmailDailyFloor || u.SentToday != 0 {
		t.Fatalf("usage: %+v", u)
	}
}
