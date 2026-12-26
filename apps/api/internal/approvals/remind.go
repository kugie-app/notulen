package approvals

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// RemindAfter is how long a step waits before its approvers are reminded.
const RemindAfter = 48 * time.Hour

// Doc is what a reminder says about a request.
type Doc struct {
	Number, Title, Name string
	Total               money.D
}

// Describe loads the Doc of each entity. A package that opens approvals adds
// itself here.
var Describe = map[string]func(ctx context.Context, q dbx.Querier, id uuid.UUID) (Doc, error){}

func init() {
	email.Templates["approvals_overdue"] = map[string]email.Template{
		"id": {Subject: "{{len .Items}} pengajuan menunggu Anda lebih dari 2 hari",
			Body: `<p>Pengajuan ini di {{.Business}} masih menunggu keputusan Anda:</p><ul>{{range .Items}}<li><b>{{.Title}}</b> dari {{.Name}}, Rp {{.Amount}} ({{.Number}})</li>{{end}}</ul>{{button .URL "Lihat dan putuskan"}}`,
			Text: "Pengajuan ini di {{.Business}} masih menunggu keputusan Anda:\n{{range .Items}}\n- {{.Title}} dari {{.Name}}, Rp {{.Amount}} ({{.Number}}){{end}}\n\nLihat dan putuskan: {{.URL}}"},
		"en": {Subject: "Waiting for you for more than 2 days: {{len .Items}}",
			Body: `<p>These requests at {{.Business}} still need your decision:</p><ul>{{range .Items}}<li><b>{{.Title}}</b> from {{.Name}}, Rp {{.Amount}} ({{.Number}})</li>{{end}}</ul>{{button .URL "Review them"}}`,
			Text: "These requests at {{.Business}} still need your decision:\n{{range .Items}}\n- {{.Title}} from {{.Name}}, Rp {{.Amount}} ({{.Number}}){{end}}\n\nReview them: {{.URL}}"},
	}
	app.RegisterActionSource("approvals_overdue", overdueSource)
	app.OnWorker(func(d *app.Deps) {
		jobs.Register(&ReminderWorker{d: d})
		jobs.RegisterDaily(jobs.Daily{Hour: 8, Within: 12 * time.Hour, Args: func() river.JobArgs { return ReminderArgs{} }})
	})
}

// ReminderArgs is the daily job that reminds approvers.
type ReminderArgs struct{}

// Kind names the job.
func (ReminderArgs) Kind() string { return "approval_reminders" }

// ReminderWorker runs ReminderArgs.
type ReminderWorker struct {
	river.WorkerDefaults[ReminderArgs]
	d *app.Deps
}

// Work sends today's reminders.
func (w *ReminderWorker) Work(ctx context.Context, _ *river.Job[ReminderArgs]) error {
	return Remind(ctx, w.d, time.Now())
}

// Remind emails every approver one list of the requests that have waited for
// them longer than RemindAfter. Each step is reminded about once.
func Remind(ctx context.Context, d *app.Deps, now time.Time) error {
	rows, err := d.Pool.Query(ctx, `SELECT DISTINCT s.business_id FROM approval_steps s LEFT JOIN approval_settings t ON t.business_id = s.business_id
		WHERE s.status = 'waiting' AND s.reminded_at IS NULL AND s.waiting_since <= $1 AND COALESCE(t.remind_approvers, true)`, now.Add(-RemindAfter))
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var failed error
	for _, id := range ids {
		// One business's problem must not keep the others from being reminded.
		if err := remindBusiness(ctx, d, id, now); err != nil {
			d.Log.Error("approval reminders failed", "business", id, "err", err)
			failed = err
		}
	}
	return failed
}

func remindBusiness(ctx context.Context, d *app.Deps, businessID uuid.UUID, now time.Time) error {
	biz, err := sqlc.New(d.Pool).GetBusiness(ctx, businessID)
	if err != nil {
		return err
	}
	ctx = audit.AsSystem(tenancy.With(ctx, tenancy.Business{ID: biz.ID, Name: biz.Name, Plan: biz.Plan, PlanUntil: biz.PlanUntil, Locale: biz.Locale, UserName: "Pengingat otomatis"}))
	return dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		type step struct {
			id, doc uuid.UUID
			entity  string
		}
		rows, err := tx.Query(ctx, `UPDATE approval_steps SET reminded_at = $2 WHERE business_id = $1 AND status = 'waiting' AND reminded_at IS NULL AND waiting_since <= $3
			RETURNING id, entity, entity_id`, biz.ID, now, now.Add(-RemindAfter))
		if err != nil {
			return err
		}
		steps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s step, err error) { return s, r.Scan(&s.id, &s.entity, &s.doc) })
		if err != nil {
			return err
		}
		type mail struct {
			to    Person
			items []MailItem
		}
		var order []uuid.UUID
		mails := map[uuid.UUID]*mail{}
		for _, s := range steps {
			describe := Describe[s.entity]
			if describe == nil {
				continue
			}
			doc, err := describe(ctx, tx, s.doc)
			if err != nil {
				return fmt.Errorf("%s %s: %w", s.entity, s.doc, err)
			}
			who, err := Waiting(ctx, tx, s.entity, s.doc)
			if err != nil {
				return err
			}
			for _, p := range who {
				m := mails[p.ID]
				if m == nil {
					m = &mail{to: p}
					mails[p.ID] = m
					order = append(order, p.ID)
				}
				m.items = append(m.items, MailItem{Name: doc.Name, Title: doc.Title, Number: doc.Number, Amount: Rupiah(doc.Total, p.Locale)})
			}
		}
		for _, id := range order {
			if err := Send(ctx, d, tx, "approvals_overdue", mails[id].to, Mail{Items: mails[id].items}, "/approvals"); err != nil {
				return err
			}
		}
		return nil
	})
}

// overdueSource puts long waits in the action center of the approver only.
// The key carries their id because snoozing is shared by the business.
func overdueSource(ctx context.Context, q dbx.Querier) ([]app.Action, error) {
	b := tenancy.From(ctx)
	if b.UserID == uuid.Nil {
		return nil, nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM approval_waiting w JOIN approval_steps s ON s.id = w.step_id LEFT JOIN approval_settings t ON t.business_id = w.business_id
		WHERE w.business_id = $1 AND w.user_id = $2 AND s.waiting_since <= $3 AND COALESCE(t.remind_approvers, true)`,
		b.ID, b.UserID, time.Now().Add(-RemindAfter)).Scan(&n); err != nil || n == 0 {
		return nil, err
	}
	en := "requests wait"
	if n == 1 {
		en = "request waits"
	}
	return []app.Action{{Key: "approvals_overdue:" + b.UserID.String(), Kind: "approvals_overdue", Tone: "warning", Priority: 25, Count: n,
		Title: fmt.Sprintf("%d pengajuan menunggu persetujuan Anda", n), Detail: "Sudah lebih dari 2 hari", Label: "Putuskan",
		TitleEn: fmt.Sprintf("%d %s for your approval", n, en), DetailEn: "For more than 2 days", LabelEn: "Review",
		Path: "/approvals"}}, nil
}
