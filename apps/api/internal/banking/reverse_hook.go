package banking

import (
	"context"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() { ledger.OnReverse(guardReversal) }

// guardReversal protects bank work when any module reverses an entry (edit,
// void, repost): lines in a completed reconciliation can't be reversed, and
// statement lines matched to the entry go back to unmatched.
func guardReversal(ctx context.Context, q dbx.Querier, entryID uuid.UUID) error {
	b := tenancy.From(ctx)
	var n int
	if err := q.QueryRow(ctx, `
		SELECT count(*) FROM bank_reconciliation_lines r JOIN journal_lines l ON l.id = r.journal_line_id
		WHERE r.business_id = $1 AND l.entry_id = $2`, b.ID, entryID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return httpjson.Conflict("reconciled", "this transaction is in a completed bank reconciliation; undo the reconciliation first")
	}
	_, err := q.Exec(ctx, `
		WITH gone AS (
			DELETE FROM bank_statement_matches m USING journal_lines l
			WHERE m.business_id = $1 AND l.id = m.journal_line_id AND l.entry_id = $2
			RETURNING m.statement_line_id
		)
		UPDATE bank_statement_lines s SET status = 'unmatched', updated_at = now()
		WHERE s.id IN (SELECT statement_line_id FROM gone)
		  AND NOT EXISTS (SELECT 1 FROM bank_statement_matches m2 WHERE m2.statement_line_id = s.id AND m2.journal_line_id NOT IN (SELECT id FROM journal_lines WHERE entry_id = $2))`, b.ID, entryID)
	return err
}
