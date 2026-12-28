// Package toolleads records who used the free document tools on the marketing
// site, and emails them a copy of their document. Visitors are not users and
// have no business, so nothing here is business-scoped or synced to the
// browser; only Kugie admins can read it.
//
// The document itself is only an email attachment: it sits in object storage
// for a week (FilesPrefix) and is never put on the lead or in a log.
package toolleads

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
)

func init() {
	app.Register(app.Module{Name: "tool_leads", Public: mountPublic})
	app.OnWorker(func(d *app.Deps) {
		jobs.Register(&RetentionWorker{d: d})
		jobs.RegisterDaily(jobs.Daily{Hour: 3, Within: retentionWindow, Args: func() river.JobArgs { return RetentionArgs{} }})
	})
}

type handlers struct{ d *app.Deps }

// document is how one tool's document is named in the email. The names are
// ours, never the visitor's.
type document struct{ file, id, en string }

var documents = map[string]document{
	"invoice":     {"invoice", "invoice", "invoice"},
	"kwitansi":    {"kwitansi", "kwitansi", "receipt"},
	"surat_jalan": {"surat-jalan", "surat jalan", "delivery note"},
	"rab":         {"rab", "RAB", "cost estimate"},
	"slip_gaji":   {"slip-gaji", "slip gaji", "payslip"},
}

func (doc document) title(locale string, template bool) string {
	switch {
	case locale == "en" && template:
		return doc.en + " template"
	case locale == "en":
		return doc.en
	case template:
		return "template " + doc.id
	}
	return doc.id
}

// MarkConverted links the lead with this address, if there is one, to the user
// who just signed up. Call it inside the sign-up transaction.
func MarkConverted(ctx context.Context, q dbx.Querier, email string, userID uuid.UUID) error {
	return sqlc.New(q).ConvertToolLead(ctx, sqlc.ConvertToolLeadParams{Email: email, UserID: userID})
}

// Refusals records addresses the mail provider refused. It is the email
// worker's jobs.LeadRefuser.
type Refusals struct{ Pool *pgxpool.Pool }

// EmailRefused marks the lead. A lead deleted in the meantime is not an error.
func (r Refusals) EmailRefused(ctx context.Context, leadID string) error {
	id, err := uuid.Parse(leadID)
	if err != nil {
		return nil
	}
	return sqlc.New(r.Pool).MarkToolLeadRefused(ctx, id)
}
