package banking

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/banking/statement"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MatchWindowDays is how far a book entry's date may be from the statement
// line's date for an amount match.
const MatchWindowDays = 3

// ImportInput is a statement file to import into a bank account.
type ImportInput struct {
	AccountID    uuid.UUID
	FileName     string
	Data         []byte
	Format       string // auto, bca, bri, mandiri, bni or custom
	Mapping      *statement.Mapping
	AttachmentID *uuid.UUID
	Year         int
}

// ImportResult reports an import.
type ImportResult struct {
	sqlc.BankStatementImport
	Skipped int `json:"skipped"`
}

// Import parses a statement file and stores its lines. Lines already
// imported (same date, amount, description and balance) are skipped, so the
// same or an overlapping file can be imported again safely.
func Import(ctx context.Context, q dbx.Querier, in ImportInput) (ImportResult, error) {
	b := tenancy.From(ctx)
	var res ImportResult
	parsed, err := parseImport(ctx, q, in)
	if err != nil {
		return res, err
	}
	qs := sqlc.New(q)
	var createdBy *uuid.UUID
	if b.UserID != uuid.Nil {
		createdBy = &b.UserID
	}
	imp, err := qs.InsertStatementImport(ctx, sqlc.InsertStatementImportParams{BusinessID: b.ID, AccountID: in.AccountID,
		AttachmentID: in.AttachmentID, FileName: in.FileName, Format: parsed.Format, RowsRead: int32(len(parsed.Lines)), CreatedBy: createdBy})
	if err != nil {
		return res, err
	}
	imported, dup := 0, 0
	for _, l := range parsed.Lines {
		_, err := qs.InsertStatementLine(ctx, sqlc.InsertStatementLineParams{BusinessID: b.ID, AccountID: in.AccountID, ImportID: &imp.ID,
			Date: l.Date, Description: l.Description, Reference: l.Reference, Amount: l.Amount, Balance: nullDec(l.Balance), Hash: l.Hash})
		if dbx.IsNoRows(err) {
			dup++
			continue
		}
		if err != nil {
			return res, err
		}
		imported++
	}
	if err := qs.UpdateStatementImportCounts(ctx, sqlc.UpdateStatementImportCountsParams{ID: imp.ID, RowsRead: int32(len(parsed.Lines)),
		RowsImported: int32(imported), RowsDuplicate: int32(dup)}); err != nil {
		return res, err
	}
	imp.RowsImported, imp.RowsDuplicate = int32(imported), int32(dup)
	res = ImportResult{BankStatementImport: imp, Skipped: parsed.Skipped}
	return res, audit.Record(ctx, q, audit.Entry{Action: "import", Entity: "bank_statement", EntityID: imp.ID,
		Summary: fmt.Sprintf("%s: %d baris baru, %d duplikat", in.FileName, imported, dup)})
}

// parseImport validates the account and format and parses the file.
func parseImport(ctx context.Context, q dbx.Querier, in ImportInput) (statement.Result, error) {
	var parsed statement.Result
	if _, err := BankAccount(ctx, q, in.AccountID, "account_id"); err != nil {
		return parsed, err
	}
	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "auto"
	}
	if _, ok := statement.Profiles[format]; !ok && format != "auto" && format != "custom" {
		return parsed, httpjson.Invalid(map[string]string{"format": "invalid_format"})
	}
	if format == "custom" && in.Mapping == nil {
		return parsed, httpjson.Invalid(map[string]string{"mapping": "required"})
	}
	rows, xlsx, err := statement.Read(in.FileName, in.Data)
	if err != nil {
		return parsed, httpjson.Invalid(map[string]string{"file": "unreadable"})
	}
	parsed, err = statement.Parse(rows, format, in.Mapping, statement.Options{XLSX: xlsx, Year: in.Year})
	if err != nil {
		return parsed, httpjson.Invalid(map[string]string{"file": "header_not_found"})
	}
	if len(parsed.Lines) == 0 {
		return parsed, httpjson.Invalid(map[string]string{"file": "no_lines"})
	}
	return parsed, nil
}

// PreviewLine is a parsed statement line in an import preview. Duplicate
// means it is already imported (or repeats an earlier row of the file) and
// would be skipped.
type PreviewLine struct {
	Row         int              `json:"row"`
	Date        datex.Date       `json:"date"`
	Description string           `json:"description"`
	Reference   string           `json:"reference"`
	Amount      decimal.Decimal  `json:"amount"`
	Balance     *decimal.Decimal `json:"balance"`
	Duplicate   bool             `json:"duplicate"`
}

// ImportPreview is what an import would do, without saving anything.
type ImportPreview struct {
	DryRun     bool          `json:"dry_run"`
	FileName   string        `json:"file_name"`
	Format     string        `json:"format"` // the detected (or chosen) format
	HeaderRow  int           `json:"header_row"`
	RowsRead   int           `json:"rows_read"`
	New        int           `json:"new"`
	Duplicates int           `json:"duplicates"`
	Skipped    int           `json:"skipped"` // rows that were not transactions
	Lines      []PreviewLine `json:"lines"`
}

// PreviewImport parses a statement file and reports its lines, the format
// detected and how many are already imported. It writes nothing.
func PreviewImport(ctx context.Context, q dbx.Querier, in ImportInput) (ImportPreview, error) {
	out := ImportPreview{DryRun: true, FileName: in.FileName, Lines: []PreviewLine{}}
	parsed, err := parseImport(ctx, q, in)
	if err != nil {
		return out, err
	}
	hashes := make([]string, len(parsed.Lines))
	for i, l := range parsed.Lines {
		hashes[i] = l.Hash
	}
	rows, err := q.Query(ctx, `SELECT hash FROM bank_statement_lines WHERE business_id = $1 AND account_id = $2 AND hash = ANY($3)`,
		tenancy.From(ctx).ID, in.AccountID, hashes)
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			rows.Close()
			return out, err
		}
		seen[h] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Format, out.HeaderRow, out.RowsRead, out.Skipped = parsed.Format, parsed.HeaderRow, len(parsed.Lines), parsed.Skipped
	for _, l := range parsed.Lines {
		dup := seen[l.Hash]
		seen[l.Hash] = true
		if dup {
			out.Duplicates++
		} else {
			out.New++
		}
		out.Lines = append(out.Lines, PreviewLine{Row: l.Row, Date: datex.Of(l.Date), Description: l.Description, Reference: l.Reference,
			Amount: l.Amount, Balance: l.Balance, Duplicate: dup})
	}
	return out, nil
}

func nullDec(d *decimal.Decimal) decimal.NullDecimal {
	if d == nil {
		return decimal.NullDecimal{}
	}
	return decimal.NullDecimal{Decimal: *d, Valid: true}
}

// Candidate is a book line on a bank account that a statement line can match.
type Candidate struct {
	JournalLineID uuid.UUID       `json:"journal_line_id"`
	EntryID       uuid.UUID       `json:"entry_id"`
	Number        string          `json:"number"`
	Date          time.Time       `json:"date"`
	SourceType    string          `json:"source_type"`
	SourceID      *uuid.UUID      `json:"source_id"`
	SourceNumber  string          `json:"source_number"`
	Memo          string          `json:"memo"`
	Description   string          `json:"description"`
	ContactID     *uuid.UUID      `json:"contact_id"`
	ContactName   string          `json:"contact_name"`
	Amount        decimal.Decimal `json:"amount"` // debit − credit: money in positive
}

// liveLinesSQL selects live (not reversed, not a reversal) journal lines on
// an account; $1 business, $2 account.
const liveLinesSQL = `
	SELECT l.id, e.id, e.number, e.date, e.source_type, e.source_id, e.source_number, e.memo, l.description, l.contact_id,
	       COALESCE(c.name, ''), l.debit - l.credit
	FROM journal_lines l
	JOIN journal_entries e ON e.id = l.entry_id
	LEFT JOIN contacts c ON c.id = l.contact_id
	WHERE l.business_id = $1 AND l.account_id = $2 AND e.reversed_by IS NULL AND e.reversal_of IS NULL`

func scanCandidates(ctx context.Context, q dbx.Querier, sql string, args ...any) ([]Candidate, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Candidate{}
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(&c.JournalLineID, &c.EntryID, &c.Number, &c.Date, &c.SourceType, &c.SourceID, &c.SourceNumber,
			&c.Memo, &c.Description, &c.ContactID, &c.ContactName, &c.Amount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UnmatchedBookLines returns live lines on account not yet matched to a
// statement line, optionally dated within [from, to].
func UnmatchedBookLines(ctx context.Context, q dbx.Querier, accountID uuid.UUID, from, to *time.Time) ([]Candidate, error) {
	return scanCandidates(ctx, q, liveLinesSQL+`
		AND NOT EXISTS (SELECT 1 FROM bank_statement_matches m WHERE m.journal_line_id = l.id)
		AND ($3::date IS NULL OR e.date >= $3) AND ($4::date IS NULL OR e.date <= $4)
		ORDER BY e.date, e.number`, tenancy.From(ctx).ID, accountID, from, to)
}

// Suggestion is a proposed match for a statement line: a book line ("match")
// an open document it pays ("payment"), or a rule ("rule").
type Suggestion struct {
	Kind      string         `json:"kind"`
	Score     int            `json:"score"`
	Reason    string         `json:"reason"` // amount_date, reference, contact, amount, rule
	Candidate *Candidate     `json:"candidate,omitempty"`
	Rule      *sqlc.BankRule `json:"rule,omitempty"`
	// DaysApart is the days between the statement line and the book line
	// (match suggestions only).
	DaysApart *int `json:"days_apart,omitempty"`
	// Document is the open invoice, bill or expense (payment suggestions only).
	Document *OpenDocument `json:"document,omitempty"`
	// Partial: the line is less than what is open on the document.
	Partial bool `json:"partial,omitempty"`
}

func compact(s string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "/", "", ".", "").Replace(s))
}

// mentions reports whether the statement description contains a document
// number of c (e.g. INV/2026/12/0007, also written without separators).
func mentions(desc string, c Candidate) bool {
	d := compact(desc)
	for _, n := range []string{c.SourceNumber, c.Number} {
		if len(n) >= 4 && strings.Contains(d, compact(n)) {
			return true
		}
	}
	return false
}

func daysApart(a, b time.Time) int {
	d := int(a.Sub(b).Hours() / 24)
	if d < 0 {
		d = -d
	}
	return d
}

// suggest scores candidates, open documents and rules for one statement line.
func suggest(l sqlc.BankStatementLine, cands []Candidate, docs []OpenDocument, rules []sqlc.BankRule) []Suggestion {
	out := suggestPayments(l, docs)
	for i := range cands {
		c := &cands[i]
		if !c.Amount.Equal(l.Amount) {
			continue
		}
		days := daysApart(c.Date, l.Date)
		ref := mentions(l.Description, *c)
		switch {
		case days <= MatchWindowDays:
			s := Suggestion{Kind: "match", Score: 90 - 10*days, Reason: "amount_date", Candidate: c, DaysApart: &days}
			if ref {
				s.Score += 10
				s.Reason = "reference"
			}
			out = append(out, s)
		case ref && days <= 60:
			out = append(out, Suggestion{Kind: "match", Score: 50, Reason: "reference", Candidate: c, DaysApart: &days})
		}
	}
	desc := strings.ToUpper(l.Description)
	for i := range rules {
		r := &rules[i]
		if !r.Active || (r.BankAccountID != nil && *r.BankAccountID != l.AccountID) {
			continue
		}
		if (r.Direction == "in" && l.Amount.IsNegative()) || (r.Direction == "out" && l.Amount.IsPositive()) {
			continue
		}
		if strings.Contains(desc, strings.ToUpper(strings.TrimSpace(r.Contains))) {
			out = append(out, Suggestion{Kind: "rule", Score: 30, Reason: "rule", Rule: r})
			break // first rule by priority wins
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// LineView is a statement line with its links and suggestions.
type LineView struct {
	sqlc.BankStatementLine
	Matches     []Candidate  `json:"matches"`
	Suggestions []Suggestion `json:"suggestions"`
}

// LineFilter filters statement lines.
type LineFilter struct {
	AccountID uuid.UUID
	Status    string
	From, To  *time.Time
	Limit     int
	Offset    int
	// Desc lists newest first (default: oldest first).
	Desc bool
}

// LinePage is a page of statement lines (GET statement-lines?paged=1).
type LinePage struct {
	Items  []LineView `json:"items"`
	Total  int        `json:"total"`
	Limit  int        `json:"limit"`
	Offset int        `json:"offset"`
}

func lineOrder(desc bool) string {
	if desc {
		return "date DESC, created_at DESC, id DESC"
	}
	return "date, created_at, id"
}

func effectiveLimit(l int) int {
	if l <= 0 || l > 1000 {
		return 200
	}
	return l
}

// CountLines counts the statement lines matching f (limit and offset
// ignored).
func CountLines(ctx context.Context, q dbx.Querier, f LineFilter) (int, error) {
	var status *string
	if f.Status != "" {
		status = &f.Status
	}
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM bank_statement_lines
		WHERE business_id = $1 AND account_id = $2 AND ($3::text IS NULL OR status = $3)
		  AND ($4::date IS NULL OR date >= $4) AND ($5::date IS NULL OR date <= $5)`,
		tenancy.From(ctx).ID, f.AccountID, status, f.From, f.To).Scan(&n)
	return n, err
}

// ListLines returns statement lines of an account with suggestions for the
// unmatched ones and the matched book lines for the others.
func ListLines(ctx context.Context, q dbx.Querier, f LineFilter) ([]LineView, error) {
	b := tenancy.From(ctx)
	f.Limit = effectiveLimit(f.Limit)
	var status *string
	if f.Status != "" {
		status = &f.Status
	}
	rows, err := q.Query(ctx, `
		SELECT id, business_id, account_id, import_id, date, description, reference, amount, balance, hash, status,
		       created_source_type, created_source_id, created_at, updated_at
		FROM bank_statement_lines
		WHERE business_id = $1 AND account_id = $2 AND ($3::text IS NULL OR status = $3)
		  AND ($4::date IS NULL OR date >= $4) AND ($5::date IS NULL OR date <= $5)
		ORDER BY `+lineOrder(f.Desc)+` LIMIT $6 OFFSET $7`, b.ID, f.AccountID, status, f.From, f.To, f.Limit, max(f.Offset, 0))
	if err != nil {
		return nil, err
	}
	var lines []sqlc.BankStatementLine
	for rows.Next() {
		var l sqlc.BankStatementLine
		if err := rows.Scan(&l.ID, &l.BusinessID, &l.AccountID, &l.ImportID, &l.Date, &l.Description, &l.Reference, &l.Amount,
			&l.Balance, &l.Hash, &l.Status, &l.CreatedSourceType, &l.CreatedSourceID, &l.CreatedAt, &l.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]LineView, 0, len(lines))
	var cands []Candidate
	var rules []sqlc.BankRule
	open := map[bool][]OpenDocument{} // by money in
	loaded := false
	for _, l := range lines {
		v := LineView{BankStatementLine: l, Matches: []Candidate{}, Suggestions: []Suggestion{}}
		if l.Status == "unmatched" {
			if !loaded {
				if cands, err = UnmatchedBookLines(ctx, q, f.AccountID, nil, nil); err != nil {
					return nil, err
				}
				if rules, err = sqlc.New(q).ListBankRules(ctx, b.ID); err != nil {
					return nil, err
				}
				loaded = true
			}
			in := l.Amount.IsPositive()
			if _, ok := open[in]; !ok {
				if open[in], err = openDocuments(ctx, q, in, nil); err != nil {
					return nil, err
				}
			}
			v.Suggestions = suggest(l, cands, open[in], rules)
		} else if l.Status != "ignored" {
			if v.Matches, err = matchesOf(ctx, q, l); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func matchesOf(ctx context.Context, q dbx.Querier, l sqlc.BankStatementLine) ([]Candidate, error) {
	return scanCandidates(ctx, q, strings.Replace(liveLinesSQL, "AND e.reversed_by IS NULL AND e.reversal_of IS NULL", "", 1)+`
		AND l.id IN (SELECT journal_line_id FROM bank_statement_matches WHERE statement_line_id = $3)
		ORDER BY e.date, e.number`, l.BusinessID, l.AccountID, l.ID)
}

// Suggest returns the suggestions for one statement line.
func Suggest(ctx context.Context, q dbx.Querier, lineID uuid.UUID) ([]Suggestion, error) {
	b := tenancy.From(ctx)
	l, err := sqlc.New(q).GetStatementLine(ctx, sqlc.GetStatementLineParams{BusinessID: b.ID, ID: lineID})
	if err != nil {
		return nil, httpjson.ErrNotFound
	}
	cands, err := UnmatchedBookLines(ctx, q, l.AccountID, nil, nil)
	if err != nil {
		return nil, err
	}
	rules, err := sqlc.New(q).ListBankRules(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	docs, err := openDocuments(ctx, q, l.Amount.IsPositive(), nil)
	if err != nil {
		return nil, err
	}
	return suggest(l, cands, docs, rules), nil
}

// Match links statement lines to book lines of the same bank account. The
// totals must be equal; one statement line may take several book lines and
// several statement lines may share one book line.
func Match(ctx context.Context, q dbx.Querier, statementLineIDs, journalLineIDs []uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	if len(statementLineIDs) == 0 || len(journalLineIDs) == 0 {
		return httpjson.Invalid(map[string]string{"statement_line_ids": "required", "journal_line_ids": "required"})
	}
	var account uuid.UUID
	stTotal := money.Zero
	for i, id := range statementLineIDs {
		l, err := qs.GetStatementLineForUpdate(ctx, sqlc.GetStatementLineForUpdateParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return httpjson.Invalid(map[string]string{"statement_line_ids": "not_found"})
		}
		if l.Status != "unmatched" {
			return httpjson.Conflict("line_not_unmatched", "statement line is already "+l.Status)
		}
		if i == 0 {
			account = l.AccountID
		} else if l.AccountID != account {
			return httpjson.Invalid(map[string]string{"statement_line_ids": "different_accounts"})
		}
		stTotal = stTotal.Add(l.Amount)
	}
	cands, err := scanCandidates(ctx, q, liveLinesSQL+` AND l.id = ANY($3)`, b.ID, account, journalLineIDs)
	if err != nil {
		return err
	}
	if len(cands) != len(uniq(journalLineIDs)) {
		return httpjson.Invalid(map[string]string{"journal_line_ids": "not_found_on_account"})
	}
	bookTotal := money.Zero
	for _, c := range cands {
		var used bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bank_statement_matches WHERE journal_line_id = $1)`, c.JournalLineID).Scan(&used); err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("already_matched", "book line "+c.Number+" is already matched")
		}
		bookTotal = bookTotal.Add(c.Amount)
	}
	if !bookTotal.Equal(stTotal) {
		return httpjson.Invalid(map[string]string{"journal_line_ids": "amount_mismatch"})
	}
	var by *uuid.UUID
	if b.UserID != uuid.Nil {
		by = &b.UserID
	}
	for _, sid := range statementLineIDs {
		for _, c := range cands {
			if err := qs.InsertStatementMatch(ctx, sqlc.InsertStatementMatchParams{BusinessID: b.ID, StatementLineID: sid, JournalLineID: c.JournalLineID, CreatedBy: by}); err != nil {
				return err
			}
		}
		if _, err := qs.SetStatementLineStatus(ctx, sqlc.SetStatementLineStatusParams{BusinessID: b.ID, ID: sid, Status: "matched"}); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "bank_statement_line", EntityID: statementLineIDs[0],
		Summary: fmt.Sprintf("Cocokkan %d baris mutasi dengan %d baris buku (Rp%s)", len(statementLineIDs), len(cands), stTotal.StringFixed(0))})
}

func uniq(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := []uuid.UUID{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Unmatch removes the links of a statement line and of every statement line
// sharing its book lines. Lines cleared in a completed reconciliation can't be
// unmatched. Documents created from the line are kept (void them separately).
func Unmatch(ctx context.Context, q dbx.Querier, lineID uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	l, err := qs.GetStatementLineForUpdate(ctx, sqlc.GetStatementLineForUpdateParams{BusinessID: b.ID, ID: lineID})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if l.Status != "matched" && l.Status != "created" {
		return httpjson.Conflict("line_not_matched", "this statement line is not matched")
	}
	var cleared bool
	if err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM bank_statement_matches m
		  JOIN bank_reconciliation_lines rl ON rl.journal_line_id = m.journal_line_id
		  JOIN bank_reconciliations r ON r.id = rl.reconciliation_id AND r.status = 'completed'
		  WHERE m.statement_line_id = $1)`, lineID).Scan(&cleared); err != nil {
		return err
	}
	if cleared {
		return httpjson.Conflict("reconciled", "this line is in a completed reconciliation; undo the reconciliation first")
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT m2.statement_line_id FROM bank_statement_matches m1
		JOIN bank_statement_matches m2 ON m2.journal_line_id = m1.journal_line_id
		WHERE m1.business_id = $1 AND m1.statement_line_id = $2`, b.ID, lineID)
	if err != nil {
		return err
	}
	group := []uuid.UUID{lineID}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if id != lineID {
			group = append(group, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range group {
		if err := qs.DeleteStatementMatches(ctx, sqlc.DeleteStatementMatchesParams{BusinessID: b.ID, StatementLineID: id}); err != nil {
			return err
		}
		if _, err := qs.SetStatementLineStatus(ctx, sqlc.SetStatementLineStatusParams{BusinessID: b.ID, ID: id, Status: "unmatched"}); err != nil {
			return err
		}
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "bank_statement_line", EntityID: lineID, Summary: "Batalkan pencocokan: " + l.Description})
}

// SetIgnored marks a statement line ignored (true) or unmatched again (false).
func SetIgnored(ctx context.Context, q dbx.Querier, lineID uuid.UUID, ignored bool) (sqlc.BankStatementLine, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	l, err := qs.GetStatementLineForUpdate(ctx, sqlc.GetStatementLineForUpdateParams{BusinessID: b.ID, ID: lineID})
	if err != nil {
		return l, httpjson.ErrNotFound
	}
	from, to := "unmatched", "ignored"
	if !ignored {
		from, to = "ignored", "unmatched"
	}
	if l.Status != from {
		return l, httpjson.Conflict("line_not_"+from, "this statement line is "+l.Status)
	}
	l, err = qs.SetStatementLineStatus(ctx, sqlc.SetStatementLineStatusParams{BusinessID: b.ID, ID: lineID, Status: to})
	if err != nil {
		return l, err
	}
	return l, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "bank_statement_line", EntityID: lineID, Summary: to + ": " + l.Description})
}

// CreateInput turns a statement line into a book transaction.
type CreateInput struct {
	// Kind: "transaction" (receive money for a positive line, spend for a
	// negative one), "transfer" (to or from another cash/bank account) or
	// "payment" (of an open invoice, bill or expense).
	Kind        string     `json:"kind"`
	AccountID   *uuid.UUID `json:"account_id"` // counter account; for transfers the other bank account
	ContactID   *uuid.UUID `json:"contact_id"`
	Description string     `json:"description"`
	RuleID      *uuid.UUID `json:"rule_id"` // take account and contact from a rule
	// For "payment": sales_invoice, purchase_bill or expense, and its id.
	DocumentType string     `json:"document_type"`
	DocumentID   *uuid.UUID `json:"document_id"`
}

// CreateFromLine posts a receive/spend transaction, a transfer or a payment
// of an open document for the statement line, dated like it, links the new bank-side journal line and
// marks the statement line "created".
func CreateFromLine(ctx context.Context, q dbx.Querier, lineID uuid.UUID, in CreateInput) (LineView, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	var v LineView
	l, err := qs.GetStatementLineForUpdate(ctx, sqlc.GetStatementLineForUpdateParams{BusinessID: b.ID, ID: lineID})
	if err != nil {
		return v, httpjson.ErrNotFound
	}
	if l.Status != "unmatched" {
		return v, httpjson.Conflict("line_not_unmatched", "statement line is already "+l.Status)
	}
	if in.RuleID != nil {
		rules, err := qs.ListBankRules(ctx, b.ID)
		if err != nil {
			return v, err
		}
		found := false
		for _, r := range rules {
			if r.ID == *in.RuleID {
				found = true
				acct := r.TargetAccountID
				in.AccountID = &acct
				if in.ContactID == nil {
					in.ContactID = r.ContactID
				}
				if in.Kind == "" {
					in.Kind = "transaction"
				}
			}
		}
		if !found {
			return v, httpjson.Invalid(map[string]string{"rule_id": "not_found"})
		}
	}
	if in.AccountID == nil && in.Kind != "payment" {
		return v, httpjson.Invalid(map[string]string{"account_id": "required"})
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		desc = l.Description
	}
	amt := l.Amount.Abs()
	var srcType string
	var srcID uuid.UUID
	switch in.Kind {
	case "", "transaction":
		kind := "receive"
		if l.Amount.IsNegative() {
			kind = "spend"
		}
		tx, err := SaveTransaction(ctx, q, nil, TxInput{Kind: kind, Date: datex.Of(l.Date), AccountID: l.AccountID, ContactID: in.ContactID,
			Memo: desc, Lines: []TxLineInput{{AccountID: *in.AccountID, Description: desc, Amount: amt}}})
		if err != nil {
			return v, err
		}
		srcType, srcID = txSource(kind), tx.ID
	case "transfer":
		ti := TransferInput{Date: datex.Of(l.Date), Amount: amt, Memo: desc, FromAccountID: *in.AccountID, ToAccountID: l.AccountID}
		if l.Amount.IsNegative() {
			ti.FromAccountID, ti.ToAccountID = l.AccountID, *in.AccountID
		}
		t, err := SaveTransfer(ctx, q, nil, ti)
		if err != nil {
			return v, err
		}
		srcType, srcID = SourceTransfer, t.ID
	case "payment":
		if srcType, srcID, err = payDocument(ctx, q, l, in); err != nil {
			return v, err
		}
	default:
		return v, httpjson.Invalid(map[string]string{"kind": "invalid"})
	}
	var jl uuid.UUID
	if err := q.QueryRow(ctx, `
		SELECT l.id FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.business_id = $1 AND e.source_type = $2 AND e.source_id = $3 AND e.reversed_by IS NULL AND e.reversal_of IS NULL
		  AND l.account_id = $4 AND l.debit - l.credit = $5
		ORDER BY l.line_no LIMIT 1`, b.ID, srcType, srcID, l.AccountID, l.Amount).Scan(&jl); err != nil {
		return v, fmt.Errorf("banking: bank line of created %s: %w", srcType, err)
	}
	var by *uuid.UUID
	if b.UserID != uuid.Nil {
		by = &b.UserID
	}
	if err := qs.InsertStatementMatch(ctx, sqlc.InsertStatementMatchParams{BusinessID: b.ID, StatementLineID: l.ID, JournalLineID: jl, CreatedBy: by}); err != nil {
		return v, err
	}
	if l, err = qs.SetStatementLineStatus(ctx, sqlc.SetStatementLineStatusParams{BusinessID: b.ID, ID: l.ID, Status: "created",
		CreatedSourceType: srcType, CreatedSourceID: &srcID}); err != nil {
		return v, err
	}
	m, err := matchesOf(ctx, q, l)
	return LineView{BankStatementLine: l, Matches: m, Suggestions: []Suggestion{}}, err
}

// RuleInput creates or updates a matching rule.
type RuleInput struct {
	Name            string     `json:"name"`
	BankAccountID   *uuid.UUID `json:"bank_account_id"`
	Contains        string     `json:"contains"`
	Direction       string     `json:"direction"`
	TargetAccountID uuid.UUID  `json:"target_account_id"`
	ContactID       *uuid.UUID `json:"contact_id"`
	Priority        *int       `json:"priority"`
	Active          *bool      `json:"active"`
}

// SaveRule creates (id nil) or updates a rule.
func SaveRule(ctx context.Context, q dbx.Querier, id *uuid.UUID, in RuleInput) (sqlc.BankRule, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	var r sqlc.BankRule
	f := map[string]string{}
	in.Name, in.Contains = strings.TrimSpace(in.Name), strings.TrimSpace(in.Contains)
	if in.Contains == "" {
		f["contains"] = "required"
	}
	if in.Name == "" {
		in.Name = in.Contains
	}
	if in.Direction == "" {
		in.Direction = "any"
	}
	if in.Direction != "any" && in.Direction != "in" && in.Direction != "out" {
		f["direction"] = "invalid"
	}
	if len(f) > 0 {
		return r, httpjson.Invalid(f)
	}
	if in.BankAccountID != nil {
		if _, err := BankAccount(ctx, q, *in.BankAccountID, "bank_account_id"); err != nil {
			return r, err
		}
	}
	if _, err := checkAccount(ctx, q, in.TargetAccountID, "target_account_id"); err != nil {
		return r, err
	}
	if err := checkContact(ctx, q, in.ContactID, "contact_id"); err != nil {
		return r, err
	}
	prio, active := 100, true
	if in.Priority != nil {
		prio = *in.Priority
	}
	if in.Active != nil {
		active = *in.Active
	}
	var err error
	if id == nil {
		r, err = qs.InsertBankRule(ctx, sqlc.InsertBankRuleParams{BusinessID: b.ID, Name: in.Name, BankAccountID: in.BankAccountID, Contains: in.Contains,
			Direction: in.Direction, TargetAccountID: in.TargetAccountID, ContactID: in.ContactID, Priority: int32(prio), Active: active})
	} else {
		r, err = qs.UpdateBankRule(ctx, sqlc.UpdateBankRuleParams{BusinessID: b.ID, ID: *id, Name: in.Name, BankAccountID: in.BankAccountID, Contains: in.Contains,
			Direction: in.Direction, TargetAccountID: in.TargetAccountID, ContactID: in.ContactID, Priority: int32(prio), Active: active})
		if dbx.IsNoRows(err) {
			return r, httpjson.ErrNotFound
		}
	}
	if err != nil {
		return r, err
	}
	action := "create"
	if id != nil {
		action = "update"
	}
	return r, audit.Record(ctx, q, audit.Entry{Action: action, Entity: "bank_rule", EntityID: r.ID, Summary: r.Name})
}
