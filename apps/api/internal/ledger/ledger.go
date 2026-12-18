// Package ledger is the double-entry core. Every document in Notulen posts
// through Post, which writes a balanced journal entry. Posted lines are
// immutable (enforced by a database trigger); a change to a document reverses
// its entries and posts new ones.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Line is one side of a posting. Exactly one of Debit and Credit is non-zero
// after normalisation; a negative amount flips sides.
type Line struct {
	AccountID   uuid.UUID
	Debit       money.D
	Credit      money.D
	ContactID   *uuid.UUID
	Description string
}

// Dr and Cr build lines.
func Dr(account uuid.UUID, amount money.D, desc string) Line {
	return Line{AccountID: account, Debit: amount, Description: desc}
}
func Cr(account uuid.UUID, amount money.D, desc string) Line {
	return Line{AccountID: account, Credit: amount, Description: desc}
}

// WithContact sets the contact on a line.
func (l Line) WithContact(id *uuid.UUID) Line { l.ContactID = id; return l }

// Entry is a journal entry to post.
type Entry struct {
	Date         time.Time
	SourceType   string // manual, opening_balance, sales_invoice, purchase_bill, ...
	SourceID     *uuid.UUID
	SourceNumber string
	Memo         string
	Lines        []Line
}

// ErrUnbalanced is returned when debits and credits differ.
var ErrUnbalanced = errors.New("ledger: entry is not balanced")

// Normalize rounds lines to 2 places, moves negative amounts to the other
// side, nets debit and credit on the same line and drops zero lines.
func Normalize(lines []Line) []Line {
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		net := money.Round2(l.Debit).Sub(money.Round2(l.Credit))
		if net.IsZero() {
			continue
		}
		if net.IsPositive() {
			l.Debit, l.Credit = net, money.Zero
		} else {
			l.Debit, l.Credit = money.Zero, net.Neg()
		}
		out = append(out, l)
	}
	return out
}

// Totals returns the debit and credit totals of lines.
func Totals(lines []Line) (debit, credit money.D) {
	debit, credit = money.Zero, money.Zero
	for _, l := range lines {
		debit = debit.Add(l.Debit)
		credit = credit.Add(l.Credit)
	}
	return
}

// Post writes e for the business in ctx and returns the entry id. It does not
// check the lock date: callers that create user documents call
// tenancy.CheckLockDate first, so system postings (year-end close) can still run.
// An entry whose lines all net to zero is skipped and returns uuid.Nil.
func Post(ctx context.Context, q dbx.Querier, e Entry) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	lines := Normalize(e.Lines)
	if len(lines) == 0 {
		return uuid.Nil, nil
	}
	d, c := Totals(lines)
	if !d.Equal(c) {
		return uuid.Nil, fmt.Errorf("%w: debit %s credit %s (%s)", ErrUnbalanced, d, c, e.SourceType)
	}
	if e.SourceType == "" {
		e.SourceType = "manual"
	}
	number, err := numbering.Next(ctx, q, b.ID, "journal", e.Date)
	if err != nil {
		return uuid.Nil, err
	}
	qs := sqlc.New(q)
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	entry, err := qs.InsertEntry(ctx, sqlc.InsertEntryParams{
		BusinessID: b.ID, Number: number, Date: e.Date, SourceType: e.SourceType,
		SourceID: e.SourceID, SourceNumber: e.SourceNumber, Memo: e.Memo, CreatedBy: createdBy,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("ledger.Post: entry: %w", err)
	}
	for i, l := range lines {
		if err := qs.InsertLine(ctx, sqlc.InsertLineParams{
			EntryID: entry.ID, BusinessID: b.ID, LineNo: int32(i + 1), AccountID: l.AccountID,
			Debit: l.Debit, Credit: l.Credit, ContactID: l.ContactID, Description: l.Description,
		}); err != nil {
			return uuid.Nil, fmt.Errorf("ledger.Post: line %d: %w", i+1, err)
		}
	}
	return entry.ID, nil
}

// Reverse posts the mirror image of entryID dated date and links the two.
// ReverseHook runs inside the transaction before an entry is reversed (and so
// before every Repost and ReverseSource). Banking uses it to refuse reversing
// lines in a completed reconciliation and to unlink statement matches.
type ReverseHook func(ctx context.Context, q dbx.Querier, entryID uuid.UUID) error

var reverseHooks []ReverseHook

// OnReverse registers a ReverseHook. Call it from a module's init.
func OnReverse(h ReverseHook) { reverseHooks = append(reverseHooks, h) }

func Reverse(ctx context.Context, q dbx.Querier, entryID uuid.UUID, date time.Time) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	orig, err := qs.GetEntry(ctx, sqlc.GetEntryParams{BusinessID: b.ID, ID: entryID})
	if err != nil {
		if dbx.IsNoRows(err) {
			return uuid.Nil, httpjson.ErrNotFound
		}
		return uuid.Nil, err
	}
	if orig.ReversedBy != nil {
		return uuid.Nil, httpjson.Conflict("already_reversed", "this entry was already reversed")
	}
	if orig.ReversalOf != nil {
		return uuid.Nil, httpjson.Conflict("is_reversal", "a reversal cannot be reversed")
	}
	for _, h := range reverseHooks {
		if err := h(ctx, q, entryID); err != nil {
			return uuid.Nil, err
		}
	}
	rows, err := qs.ListEntryLines(ctx, entryID)
	if err != nil {
		return uuid.Nil, err
	}
	number, err := numbering.Next(ctx, q, b.ID, "journal", date)
	if err != nil {
		return uuid.Nil, err
	}
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	rev, err := qs.InsertEntry(ctx, sqlc.InsertEntryParams{
		BusinessID: b.ID, Number: number, Date: date, SourceType: orig.SourceType, SourceID: orig.SourceID,
		SourceNumber: orig.SourceNumber, Memo: "Reversal of " + orig.Number, ReversalOf: &orig.ID, CreatedBy: createdBy,
	})
	if err != nil {
		return uuid.Nil, err
	}
	for i, l := range rows {
		if err := qs.InsertLine(ctx, sqlc.InsertLineParams{
			EntryID: rev.ID, BusinessID: b.ID, LineNo: int32(i + 1), AccountID: l.AccountID,
			Debit: l.Credit, Credit: l.Debit, ContactID: l.ContactID, Description: l.Description,
		}); err != nil {
			return uuid.Nil, err
		}
	}
	if err := qs.SetReversedBy(ctx, sqlc.SetReversedByParams{BusinessID: b.ID, ID: orig.ID, ReversedBy: &rev.ID}); err != nil {
		return uuid.Nil, err
	}
	return rev.ID, nil
}

// ReverseSource reverses every live entry posted by a document. Documents
// call it before re-posting after an edit, and when voided or deleted. The
// reversal is dated like the original so the books for that date are right.
func ReverseSource(ctx context.Context, q dbx.Querier, sourceType string, sourceID uuid.UUID) error {
	b := tenancy.From(ctx)
	entries, err := sqlc.New(q).ActiveEntriesForSource(ctx, sqlc.ActiveEntriesForSourceParams{
		BusinessID: b.ID, SourceType: sourceType, SourceID: &sourceID,
	})
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, err := Reverse(ctx, q, e.ID, e.Date); err != nil {
			return err
		}
	}
	return nil
}

// Repost reverses whatever sourceID posted before and posts e in its place.
func Repost(ctx context.Context, q dbx.Querier, e Entry) (uuid.UUID, error) {
	if e.SourceID == nil {
		return uuid.Nil, errors.New("ledger.Repost: SourceID required")
	}
	if err := ReverseSource(ctx, q, e.SourceType, *e.SourceID); err != nil {
		return uuid.Nil, err
	}
	return Post(ctx, q, e)
}

// Mapped returns the account mapped to key for the business in ctx and marks
// the mapping as used.
func Mapped(ctx context.Context, q dbx.Querier, key string) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	m, err := qs.GetMapping(ctx, sqlc.GetMappingParams{BusinessID: b.ID, Key: key})
	if err != nil {
		if dbx.IsNoRows(err) {
			return uuid.Nil, httpjson.Conflict("mapping_missing", "no account is mapped for "+key+"; set it in Settings > Account mapping")
		}
		return uuid.Nil, err
	}
	if m.UsedAt == nil {
		if err := qs.MarkMappingUsed(ctx, sqlc.MarkMappingUsedParams{BusinessID: b.ID, Key: key}); err != nil {
			return uuid.Nil, err
		}
	}
	return m.AccountID, nil
}

// Mappings resolves several keys at once.
func Mappings(ctx context.Context, q dbx.Querier, keys ...string) (map[string]uuid.UUID, error) {
	out := make(map[string]uuid.UUID, len(keys))
	for _, k := range keys {
		id, err := Mapped(ctx, q, k)
		if err != nil {
			return nil, err
		}
		out[k] = id
	}
	return out, nil
}

// SeedChart creates the default chart of accounts and mappings for a new
// business. ctx need not carry a business.
func SeedChart(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	qs := sqlc.New(q)
	ids := map[string]uuid.UUID{}
	for _, s := range DefaultChart {
		var parent *uuid.UUID
		if s.Parent != "" {
			p := ids[s.Parent]
			parent = &p
		}
		a, err := qs.InsertAccount(ctx, sqlc.InsertAccountParams{
			BusinessID: businessID, Code: s.Code, Name: s.Name, NameEn: s.NameEn,
			Category: s.Category, ParentID: parent, IsHeader: s.Header,
		})
		if err != nil {
			return fmt.Errorf("ledger.SeedChart %s: %w", s.Code, err)
		}
		ids[s.Code] = a.ID
		for _, key := range s.Mapping {
			if err := qs.UpsertMapping(ctx, sqlc.UpsertMappingParams{BusinessID: businessID, Key: key, AccountID: a.ID}); err != nil {
				return err
			}
		}
	}
	return nil
}

// sortedKeys is used by tests and reports for stable output.
func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
