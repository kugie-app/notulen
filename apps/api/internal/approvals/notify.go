package approvals

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Mail fills an email about a request. Business and URL are set by Send.
type Mail struct {
	Name, Title, Number, Amount, Business, Note, URL string
	Items                                            []MailItem
}

// MailItem is a request in a list.
type MailItem struct{ Name, Title, Number, Amount string }

// Rupiah formats an amount for an email in locale.
func Rupiah(a money.D, locale string) string { return export.FormatAmount(a, 0, locale) }

// Send emails to about a request, in their language. path is the page in the
// business to open. Nothing is sent to someone without an address.
func Send(ctx context.Context, d *app.Deps, tx pgx.Tx, template string, to Person, data Mail, path string) error {
	if d == nil || to.Email == "" {
		return nil
	}
	b := tenancy.From(ctx)
	data.Business = b.Name
	data.URL = fmt.Sprintf("%s/b/%s%s", d.Cfg.AppBaseURL, b.ID, path)
	msg, err := email.Render(template, to.Locale, data, app.Footer(b))
	if err != nil {
		return err
	}
	return d.SendEmail(ctx, tx, email.Message{Sender: email.SenderNotifications, To: []string{to.Email}, Subject: msg.Subject, HTML: msg.HTML, Text: msg.Text, MessageID: template + "-" + uuid.NewString()})
}

// Member is who to email about their own request. Someone who left the
// business comes back empty and gets no more email about it.
func Member(ctx context.Context, q dbx.Querier, id *uuid.UUID) (Person, error) {
	var p Person
	if id == nil {
		return p, nil
	}
	err := q.QueryRow(ctx, `SELECT u.id, u.name, u.email, u.locale FROM users u JOIN memberships m ON m.user_id = u.id AND m.business_id = $1 WHERE u.id = $2`,
		tenancy.From(ctx).ID, *id).Scan(&p.ID, &p.Name, &p.Email, &p.Locale)
	if dbx.IsNoRows(err) {
		return p, nil
	}
	return p, err
}
