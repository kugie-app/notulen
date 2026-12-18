// Package emailx sends customer-facing email for a business (invoices,
// payment reminders, receipts, statements) under the plan's sending limit
// (PRO-2007), logs every message in email_log, and serves GET /email-log.
//
// Account email (verify, magic link, reset, invite, plan notices) does not go
// through here: it uses app.Deps.SendEmail directly and is never counted or
// blocked.
package emailx

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "email", Mount: Mount})
}

// Mount adds GET /email-log and GET /email-usage.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModSettings, tenancy.View)
	r.With(view).Method("GET", "/email-log", httpjson.Handler(h.list))
	r.With(view).Method("GET", "/email-usage", httpjson.Handler(h.usage))
}

// CustomerEmail is one customer-facing message.
type CustomerEmail struct {
	Kind     string     // invoice, reminder, receipt, statement, ...
	Entity   string     // optional: the document it is about, e.g. sales_invoice
	EntityID *uuid.UUID // optional
	// Message is the rendered email. Sender, FromEmail and MessageID are set
	// here; FromName defaults to the business name and ReplyTo to the
	// business email.
	Message email.Message
}

// ErrLimitReached is returned when the business has used today's cap.
func ErrLimitReached(cap int) *httpjson.Error {
	return httpjson.NewError(http.StatusPaymentRequired, "email_limit_reached",
		fmt.Sprintf("this business has sent its %d customer emails for today; the limit resets at midnight WIB", cap))
}

// SendCustomerEmail checks the daily cap, logs the email and queues it,
// all inside tx: if tx rolls back nothing is sent or counted. It returns the
// email_log id. On Pro, a verified sender_email is used as the From address.
// Writes an audit "send" entry for the business in ctx.
func SendCustomerEmail(ctx context.Context, tx pgx.Tx, d *app.Deps, b tenancy.Business, m CustomerEmail, attachments ...jobs.AttachmentRef) (uuid.UUID, error) {
	if len(m.Message.To) == 0 {
		return uuid.Nil, httpjson.Invalid(map[string]string{"to": "required"})
	}
	if m.Kind == "" {
		return uuid.Nil, fmt.Errorf("emailx: Kind required")
	}
	// Serialise sends per business so concurrent requests can't both pass the cap.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('email_log:' || $1::text, 0))`, b.ID); err != nil {
		return uuid.Nil, err
	}
	q := sqlc.New(tx)
	cap, err := plans.EmailDailyCap(ctx, tx, b.ID)
	if err != nil {
		return uuid.Nil, err
	}
	sent, err := q.CountEmailsSince(ctx, sqlc.CountEmailsSinceParams{BusinessID: b.ID, CreatedAt: plans.StartOfDay(time.Now())})
	if err != nil {
		return uuid.Nil, err
	}
	if int(sent) >= cap {
		return uuid.Nil, ErrLimitReached(cap)
	}
	biz, err := q.GetBusiness(ctx, b.ID)
	if err != nil {
		return uuid.Nil, err
	}
	msg := m.Message
	msg.Sender = email.SenderNotifications
	msg.FromEmail = ""
	if msg.FromName == "" {
		msg.FromName = biz.Name
	}
	if msg.ReplyTo == "" && biz.Email != "" {
		msg.ReplyTo = biz.Email
	}
	if plans.For(d.Cfg, b).SenderDomain && biz.SenderDomainVerified && biz.SenderEmail != "" {
		msg.FromEmail = biz.SenderEmail
	}
	from := msg.FromEmail
	if from == "" {
		from = d.Cfg.InfobipFromNotificationsEmail
	}
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	row, err := q.InsertEmailLog(ctx, sqlc.InsertEmailLogParams{
		BusinessID: b.ID, Kind: m.Kind, Entity: m.Entity, EntityID: m.EntityID, ToAddresses: msg.To,
		CcAddresses: nonNil(msg.CC), FromAddress: from, Subject: msg.Subject, CreatedBy: createdBy,
	})
	if err != nil {
		return uuid.Nil, err
	}
	if msg.MessageID == "" {
		msg.MessageID = "email-" + row.ID.String()
	}
	if err := d.Enqueue(ctx, tx, jobs.SendEmailArgs{Message: msg, AttachmentKeys: attachments, EmailLogID: row.ID.String()}); err != nil {
		return uuid.Nil, err
	}
	entityID := row.ID
	if m.EntityID != nil {
		entityID = *m.EntityID
	}
	entity := m.Entity
	if entity == "" {
		entity = "email"
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "send", Entity: entity, EntityID: entityID,
		Summary: m.Kind + " to " + strings.Join(msg.To, ", ")}); err != nil {
		return uuid.Nil, err
	}
	return row.ID, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Logger records send results from the email worker into email_log.
type Logger struct{ Pool *pgxpool.Pool }

// Sent marks the log row sent.
func (l Logger) Sent(ctx context.Context, logID, providerID string) error {
	id, err := uuid.Parse(logID)
	if err != nil {
		return nil
	}
	return sqlc.New(l.Pool).MarkEmailSent(ctx, sqlc.MarkEmailSentParams{ID: id, ProviderMessageID: providerID})
}

// Failed marks the log row failed.
func (l Logger) Failed(ctx context.Context, logID, reason string) error {
	id, err := uuid.Parse(logID)
	if err != nil {
		return nil
	}
	if len(reason) > 500 {
		reason = reason[:500]
	}
	return sqlc.New(l.Pool).MarkEmailFailed(ctx, sqlc.MarkEmailFailedParams{ID: id, Error: reason})
}

type handlers struct{ d *app.Deps }

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	qv := r.URL.Query()
	p := sqlc.ListEmailLogParams{BusinessID: tenancy.From(r.Context()).ID, Lim: 100}
	if v, err := strconv.Atoi(qv.Get("limit")); err == nil && v > 0 && v <= 500 {
		p.Lim = int32(v)
	}
	if v := qv.Get("entity"); v != "" {
		p.Entity = &v
	}
	if v, err := uuid.Parse(qv.Get("entity_id")); err == nil {
		p.EntityID = &v
	}
	if v, err := time.Parse(time.RFC3339Nano, qv.Get("before")); err == nil {
		p.Before = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListEmailLog(r.Context(), p)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

// Usage is today's customer email count against the cap.
type Usage struct {
	SentToday int       `json:"sent_today"`
	DailyCap  int       `json:"daily_cap"`
	ResetsAt  time.Time `json:"resets_at"`
}

// TodayUsage returns the business's customer email usage for today.
func TodayUsage(ctx context.Context, q dbx.Querier, businessID uuid.UUID) (Usage, error) {
	start := plans.StartOfDay(time.Now())
	n, err := sqlc.New(q).CountEmailsSince(ctx, sqlc.CountEmailsSinceParams{BusinessID: businessID, CreatedAt: start})
	if err != nil {
		return Usage{}, err
	}
	cap, err := plans.EmailDailyCap(ctx, q, businessID)
	if err != nil {
		return Usage{}, err
	}
	return Usage{SentToday: int(n), DailyCap: cap, ResetsAt: start.AddDate(0, 0, 1)}, nil
}

func (h *handlers) usage(w http.ResponseWriter, r *http.Request) error {
	u, err := TodayUsage(r.Context(), h.d.Pool, tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	httpjson.OK(w, u)
	return nil
}
