package plans

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// ReminderLead is how long before plan_until the owner is emailed.
const ReminderLead = 7

func init() {
	email.Templates["plan_expiring"] = map[string]email.Template{
		"id": {Subject: "Notulen Pro untuk {{.Business}} berakhir {{.Until}}",
			Body: `<p>Halo {{.Name}},</p><p>Paket Notulen Pro untuk <b>{{.Business}}</b> berakhir pada {{.Until}}. Setelah itu usaha Anda pindah ke paket Free: pembukuan tetap jalan, tetapi merek Notulen kembali muncul di faktur, email dari domain sendiri berhenti, dan akses tulis lewat agen AI ditutup. File Anda tetap bisa dibuka dan diunduh; jika lebih dari 1 GB, unggahan baru ditunda sampai di bawah 1 GB.</p>{{button .URL "Perpanjang Pro"}}`,
			Text: "Halo {{.Name}},\n\nNotulen Pro untuk {{.Business}} berakhir pada {{.Until}}. Perpanjang: {{.URL}}"},
		"en": {Subject: "Notulen Pro for {{.Business}} ends on {{.Until}}",
			Body: `<p>Hi {{.Name}},</p><p>Notulen Pro for <b>{{.Business}}</b> ends on {{.Until}}. After that the business moves to Free: the books keep working, but Notulen branding returns on invoices, email from your own domain stops, and AI agents become read only. Your files stay readable and downloadable; above 1 GB, new uploads wait until usage is back under 1 GB.</p>{{button .URL "Renew Pro"}}`,
			Text: "Hi {{.Name}},\n\nNotulen Pro for {{.Business}} ends on {{.Until}}. Renew: {{.URL}}"},
	}
	app.OnWorker(func(d *app.Deps) {
		jobs.Register(&ExpiryWorker{D: d})
		jobs.RegisterDaily(jobs.Daily{Minute: 10, Within: 24 * time.Hour, Args: func() river.JobArgs { return ExpiryArgs{} }})
	})
}

// ExpiryArgs runs the daily plan expiry sweep.
type ExpiryArgs struct{}

func (ExpiryArgs) Kind() string { return "plan_expiry" }

// ExpiryWorker downgrades expired Pro plans and reminds owners.
type ExpiryWorker struct {
	river.WorkerDefaults[ExpiryArgs]
	D *app.Deps
}

func (w *ExpiryWorker) Work(ctx context.Context, _ *river.Job[ExpiryArgs]) error {
	_, _, err := RunExpiry(ctx, w.D, time.Now())
	return err
}

// RunExpiry downgrades every Pro plan whose plan_until is before today (WIB)
// to Free, and emails the owner of every Pro plan ending in ReminderLead
// days, once per plan_until date. It returns the counts.
func RunExpiry(ctx context.Context, d *app.Deps, now time.Time) (downgraded, reminded int, err error) {
	today := Today(now)
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		rows, err := q.DowngradeExpiredPlans(ctx, today)
		if err != nil {
			return err
		}
		for _, r := range rows {
			bctx := audit.AsSystem(tenancy.With(ctx, tenancy.Business{ID: r.ID, Name: r.Name}))
			if err := audit.Record(bctx, tx, audit.Entry{Action: "update", Entity: "plan", EntityID: r.ID, Summary: "Pro expired; moved to Free"}); err != nil {
				return err
			}
		}
		downgraded = len(rows)

		due, err := q.PlansExpiringOn(ctx, today.AddDate(0, 0, ReminderLead))
		if err != nil {
			return err
		}
		for _, b := range due {
			until := ""
			if b.PlanUntil != nil {
				until = b.PlanUntil.Format("2006-01-02")
			}
			msg, err := email.Render("plan_expiring", b.Locale, map[string]any{
				"Name": b.OwnerName, "Business": b.Name, "Until": until,
				"URL": fmt.Sprintf("%s/b/%s/settings/plan", d.Cfg.AppBaseURL, b.ID),
			}, "")
			if err != nil {
				return err
			}
			// Account mail about Notulen itself: never counted as customer email.
			if err := d.SendEmail(ctx, tx, email.Message{
				Sender: email.SenderNotifications, To: []string{b.OwnerEmail}, Subject: msg.Subject, HTML: msg.HTML, Text: msg.Text,
				MessageID: "plan-expiring-" + b.ID.String() + "-" + until,
			}); err != nil {
				return err
			}
			if err := q.MarkPlanReminded(ctx, b.ID); err != nil {
				return err
			}
		}
		reminded = len(due)
		return nil
	})
	return downgraded, reminded, err
}
