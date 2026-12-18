package banking

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// A reconciliation session compares the bank's statement end balance with
// the book lines ticked as cleared: every line cleared in earlier completed
// sessions plus the lines ticked in this one. Difference = statement end
// balance − cleared balance; a session completes only at zero.

// ReconcileLine is a book line in a session.
type ReconcileLine struct {
	Candidate
	Cleared bool `json:"cleared"`
	Matched bool `json:"matched"` // linked to a statement line
}

// ReconcileView is a session with its lines.
type ReconcileView struct {
	sqlc.BankReconciliation
	PreviousCleared decimal.Decimal `json:"previous_cleared_balance"`
	BookBalance     decimal.Decimal `json:"book_balance"`
	Lines           []ReconcileLine `json:"lines"`
}

// ReconcileInput starts a session.
type ReconcileInput struct {
	AccountID           uuid.UUID       `json:"account_id"`
	StatementEndDate    datex.Date      `json:"statement_end_date"`
	StatementEndBalance decimal.Decimal `json:"statement_end_balance"`
}

// StartReconciliation opens a session and ticks every uncleared book line
// up to the end date that is matched to a statement line.
func StartReconciliation(ctx context.Context, q dbx.Querier, in ReconcileInput) (ReconcileView, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	if in.StatementEndDate.IsZero() {
		return ReconcileView{}, httpjson.Invalid(map[string]string{"statement_end_date": "required"})
	}
	if _, err := BankAccount(ctx, q, in.AccountID, "account_id"); err != nil {
		return ReconcileView{}, err
	}
	last, err := qs.LatestCompletedReconciliation(ctx, sqlc.LatestCompletedReconciliationParams{BusinessID: b.ID, AccountID: in.AccountID})
	if err == nil && !in.StatementEndDate.After(last.StatementEndDate) {
		return ReconcileView{}, httpjson.Invalid(map[string]string{"statement_end_date": "not_after_last_reconciliation"})
	} else if err != nil && !dbx.IsNoRows(err) {
		return ReconcileView{}, err
	}
	var by *uuid.UUID
	if b.UserID != uuid.Nil {
		by = &b.UserID
	}
	r, err := qs.InsertReconciliation(ctx, sqlc.InsertReconciliationParams{BusinessID: b.ID, AccountID: in.AccountID,
		StatementEndDate: in.StatementEndDate.Time, StatementEndBalance: money.Round2(in.StatementEndBalance), CreatedBy: by})
	if err != nil {
		if dbx.IsUniqueViolation(err) {
			return ReconcileView{}, httpjson.Conflict("reconciliation_open", "finish or delete the open reconciliation of this account first")
		}
		return ReconcileView{}, err
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO bank_reconciliation_lines (reconciliation_id, business_id, journal_line_id)
		SELECT $3, $1, l.id FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND l.account_id = $2 AND e.date <= $4
		  AND e.reversed_by IS NULL AND e.reversal_of IS NULL
		  AND EXISTS (SELECT 1 FROM bank_statement_matches m WHERE m.journal_line_id = l.id)
		  AND NOT EXISTS (SELECT 1 FROM bank_reconciliation_lines rl WHERE rl.journal_line_id = l.id)`,
		b.ID, in.AccountID, r.ID, r.StatementEndDate); err != nil {
		return ReconcileView{}, err
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "bank_reconciliation", EntityID: r.ID,
		Summary: fmt.Sprintf("Rekonsiliasi s.d. %s, saldo Rp%s", r.StatementEndDate.Format(datex.Layout), r.StatementEndBalance.StringFixed(0))}); err != nil {
		return ReconcileView{}, err
	}
	return refresh(ctx, q, r.ID, "", nil)
}

// GetReconciliation loads a session with its lines and up-to-date totals.
func GetReconciliation(ctx context.Context, q dbx.Querier, id uuid.UUID) (ReconcileView, error) {
	return load(ctx, q, id)
}

func load(ctx context.Context, q dbx.Querier, id uuid.UUID) (ReconcileView, error) {
	b := tenancy.From(ctx)
	r, err := sqlc.New(q).GetReconciliation(ctx, sqlc.GetReconciliationParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return ReconcileView{}, httpjson.ErrNotFound
	}
	v := ReconcileView{BankReconciliation: r}
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(sum(l.debit - l.credit), 0) FROM bank_reconciliation_lines rl
		JOIN bank_reconciliations r ON r.id = rl.reconciliation_id
		JOIN journal_lines l ON l.id = rl.journal_line_id
		WHERE r.business_id = $1 AND r.account_id = $2 AND r.status = 'completed' AND r.id <> $3`, b.ID, r.AccountID, r.ID).Scan(&v.PreviousCleared); err != nil {
		return v, err
	}
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(sum(l.debit - l.credit), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND l.account_id = $2 AND e.date <= $3`, b.ID, r.AccountID, r.StatementEndDate).Scan(&v.BookBalance); err != nil {
		return v, err
	}
	// This session's cleared lines, plus (while open) the uncleared live lines up to the end date.
	cands, err := scanCandidates(ctx, q, liveLinesSQL+`
		AND (l.id IN (SELECT journal_line_id FROM bank_reconciliation_lines WHERE reconciliation_id = $3)
		  OR ($5 AND e.date <= $4 AND NOT EXISTS (SELECT 1 FROM bank_reconciliation_lines rl WHERE rl.journal_line_id = l.id)))
		ORDER BY e.date, e.number`, b.ID, r.AccountID, r.ID, r.StatementEndDate, r.Status == "open")
	if err != nil {
		return v, err
	}
	cleared := map[uuid.UUID]bool{}
	rows, err := q.Query(ctx, `SELECT journal_line_id FROM bank_reconciliation_lines WHERE reconciliation_id = $1`, r.ID)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return v, err
		}
		cleared[id] = true
	}
	rows.Close()
	matched := map[uuid.UUID]bool{}
	mrows, err := q.Query(ctx, `SELECT DISTINCT m.journal_line_id FROM bank_statement_matches m JOIN journal_lines l ON l.id = m.journal_line_id
		WHERE m.business_id = $1 AND l.account_id = $2`, b.ID, r.AccountID)
	if err != nil {
		return v, err
	}
	for mrows.Next() {
		var id uuid.UUID
		if err := mrows.Scan(&id); err != nil {
			mrows.Close()
			return v, err
		}
		matched[id] = true
	}
	mrows.Close()
	v.Lines = make([]ReconcileLine, 0, len(cands))
	for _, c := range cands {
		v.Lines = append(v.Lines, ReconcileLine{Candidate: c, Cleared: cleared[c.JournalLineID], Matched: matched[c.JournalLineID]})
	}
	return v, nil
}

// refresh recomputes the totals of an open session, optionally changing its
// status, and returns it.
func refresh(ctx context.Context, q dbx.Querier, id uuid.UUID, status string, completedAt *time.Time) (ReconcileView, error) {
	v, err := load(ctx, q, id)
	if err != nil {
		return v, err
	}
	cur := money.Zero
	for _, l := range v.Lines {
		if l.Cleared {
			cur = cur.Add(l.Amount)
		}
	}
	clearedBal := v.PreviousCleared.Add(cur)
	diff := v.StatementEndBalance.Sub(clearedBal)
	if status == "" {
		status = v.Status
	}
	r, err := sqlc.New(q).SetReconciliationTotals(ctx, sqlc.SetReconciliationTotalsParams{BusinessID: v.BusinessID, ID: id,
		StatementEndDate: v.StatementEndDate, StatementEndBalance: v.StatementEndBalance, ClearedBalance: clearedBal, Difference: diff,
		Status: status, CompletedAt: completedAt})
	if err != nil {
		return v, err
	}
	v.BankReconciliation = r
	return v, nil
}

// UpdateReconciliation ticks (add) and unticks (remove) book lines of an open
// session and optionally changes its statement balance.
func UpdateReconciliation(ctx context.Context, q dbx.Querier, id uuid.UUID, add, remove []uuid.UUID, endBalance *decimal.Decimal) (ReconcileView, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	r, err := qs.GetReconciliationForUpdate(ctx, sqlc.GetReconciliationForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return ReconcileView{}, httpjson.ErrNotFound
	}
	if r.Status != "open" {
		return ReconcileView{}, httpjson.Conflict("reconciliation_completed", "undo the reconciliation to change it")
	}
	if len(add) > 0 {
		ok, err := scanCandidates(ctx, q, liveLinesSQL+` AND l.id = ANY($3) AND e.date <= $4`, b.ID, r.AccountID, add, r.StatementEndDate)
		if err != nil {
			return ReconcileView{}, err
		}
		if len(ok) != len(uniq(add)) {
			return ReconcileView{}, httpjson.Invalid(map[string]string{"add": "not_found_on_account"})
		}
		for _, c := range ok {
			var other bool
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bank_reconciliation_lines WHERE journal_line_id = $1 AND reconciliation_id <> $2)`,
				c.JournalLineID, id).Scan(&other); err != nil {
				return ReconcileView{}, err
			}
			if other {
				return ReconcileView{}, httpjson.Conflict("already_reconciled", "line "+c.Number+" is cleared in another reconciliation")
			}
			if err := qs.InsertReconciliationLine(ctx, sqlc.InsertReconciliationLineParams{ReconciliationID: id, BusinessID: b.ID, JournalLineID: c.JournalLineID}); err != nil {
				return ReconcileView{}, err
			}
		}
	}
	for _, jl := range remove {
		if err := qs.DeleteReconciliationLine(ctx, sqlc.DeleteReconciliationLineParams{ReconciliationID: id, JournalLineID: jl}); err != nil {
			return ReconcileView{}, err
		}
	}
	if endBalance != nil {
		if _, err := qs.SetReconciliationTotals(ctx, sqlc.SetReconciliationTotalsParams{BusinessID: b.ID, ID: id, StatementEndDate: r.StatementEndDate,
			StatementEndBalance: money.Round2(*endBalance), ClearedBalance: r.ClearedBalance, Difference: r.Difference, Status: r.Status}); err != nil {
			return ReconcileView{}, err
		}
	}
	return refresh(ctx, q, id, "", nil)
}

// CompleteReconciliation closes a session whose difference is zero.
func CompleteReconciliation(ctx context.Context, q dbx.Querier, id uuid.UUID) (ReconcileView, error) {
	b := tenancy.From(ctx)
	r, err := sqlc.New(q).GetReconciliationForUpdate(ctx, sqlc.GetReconciliationForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return ReconcileView{}, httpjson.ErrNotFound
	}
	if r.Status != "open" {
		return ReconcileView{}, httpjson.Conflict("reconciliation_completed", "this reconciliation is already completed")
	}
	v, err := refresh(ctx, q, id, "", nil)
	if err != nil {
		return v, err
	}
	if !v.Difference.IsZero() {
		return v, httpjson.Conflict("reconciliation_difference", "the difference must be zero, it is "+v.Difference.StringFixed(2))
	}
	now := time.Now()
	v, err = refresh(ctx, q, id, "completed", &now)
	if err != nil {
		return v, err
	}
	return v, audit.Record(ctx, q, audit.Entry{Action: "post", Entity: "bank_reconciliation", EntityID: id,
		Summary: fmt.Sprintf("Rekonsiliasi selesai s.d. %s", r.StatementEndDate.Format(datex.Layout))})
}

// UndoReconciliation deletes a session (open, or the latest completed one of
// its account), so its lines become uncleared again.
func UndoReconciliation(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	r, err := qs.GetReconciliationForUpdate(ctx, sqlc.GetReconciliationForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if r.Status == "completed" {
		last, err := qs.LatestCompletedReconciliation(ctx, sqlc.LatestCompletedReconciliationParams{BusinessID: b.ID, AccountID: r.AccountID})
		if err != nil {
			return err
		}
		if last.ID != r.ID {
			return httpjson.Conflict("not_latest_reconciliation", "undo the later reconciliations of this account first")
		}
		var open bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bank_reconciliations WHERE business_id = $1 AND account_id = $2 AND status = 'open')`,
			b.ID, r.AccountID).Scan(&open); err != nil {
			return err
		}
		if open {
			return httpjson.Conflict("reconciliation_open", "delete the open reconciliation of this account first")
		}
	}
	if err := qs.DeleteReconciliation(ctx, sqlc.DeleteReconciliationParams{BusinessID: b.ID, ID: id}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: "bank_reconciliation", EntityID: id,
		Summary: fmt.Sprintf("Rekonsiliasi s.d. %s dibatalkan", r.StatementEndDate.Format(datex.Layout))})
}
