package ledger

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// PostManual validates and posts a manual journal for the business in ctx and
// records it in the audit trail. Used by POST /journals and the MCP
// create_journal tool.
func PostManual(ctx context.Context, q dbx.Querier, date time.Time, memo string, req []JournalLineReq) (uuid.UUID, error) {
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return uuid.Nil, err
	}
	lines := make([]Line, 0, len(req))
	for _, l := range req {
		lines = append(lines, Line{AccountID: l.AccountID, Debit: l.Debit, Credit: l.Credit, ContactID: l.ContactID, Description: l.Description})
	}
	n := Normalize(lines)
	d, c := Totals(n)
	if len(n) < 2 || !d.Equal(c) {
		return uuid.Nil, httpjson.Invalid(map[string]string{"lines": "unbalanced"})
	}
	if err := checkAccounts(ctx, q, n); err != nil {
		return uuid.Nil, err
	}
	id, err := Post(ctx, q, Entry{Date: date, SourceType: "manual", Memo: memo, Lines: n})
	if err != nil {
		return uuid.Nil, err
	}
	return id, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "journal", EntityID: id, Summary: memo + " " + d.StringFixed(2)})
}

// ReverseManual reverses a manual journal, dated date or (nil) like the
// original, and records it in the audit trail. Entries posted by documents
// must be changed through their document instead.
func ReverseManual(ctx context.Context, q dbx.Querier, id uuid.UUID, date *time.Time) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	e, err := sqlc.New(q).GetEntry(ctx, sqlc.GetEntryParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return uuid.Nil, httpjson.ErrNotFound
	}
	if e.SourceType != "manual" {
		return uuid.Nil, httpjson.Conflict("not_manual", "this entry belongs to a document; change or void the document instead")
	}
	d := e.Date
	if date != nil {
		d = *date
	}
	if err := tenancy.CheckLockDate(ctx, d); err != nil {
		return uuid.Nil, err
	}
	rev, err := Reverse(ctx, q, id, d)
	if err != nil {
		return uuid.Nil, err
	}
	return rev, audit.Record(ctx, q, audit.Entry{Action: "reverse", Entity: "journal", EntityID: id, Summary: e.Number})
}
