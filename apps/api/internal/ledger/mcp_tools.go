package ledger

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MCP tools for the ledger (PRO-2006). Amounts are decimal strings, dates
// YYYY-MM-DD. Balances are shown in each account's normal direction.

func init() {
	read := func(name, desc string) app.MCPTool {
		return app.MCPTool{Name: name, Description: desc, Module: tenancy.ModLedger, Action: tenancy.View}
	}
	app.RegisterMCPTool(app.MCPToolOf(read("list_accounts",
		"List the chart of accounts with each account's balance (in its normal direction) as of a date. Amounts are IDR decimal strings."), mcpListAccounts))
	app.RegisterMCPTool(app.MCPToolOf(read("get_account_ledger",
		"General ledger of one account between two dates: opening balance and every line with a running balance (debit minus credit)."), mcpAccountLedger))
	app.RegisterMCPTool(app.MCPToolOf(read("list_journals",
		"List journal entries between two dates (default: this month), newest first. Filter by source_type (manual, sales_invoice, ...)."), mcpListJournals))
	app.RegisterMCPTool(app.MCPToolOf(read("get_journal",
		"Get one journal entry with its lines, by id or by number (e.g. JU/2026/12/0001)."), mcpGetJournal))
	app.RegisterMCPTool(app.MCPToolOf(read("trial_balance",
		"Trial balance as of a date: debit and credit balance per account with totals. Optionally only movements from a start date."), mcpTrialBalance))
	app.RegisterMCPTool(app.MCPToolOf(read("search",
		"Search accounts (code or name) and journal entries (number, memo or source number) by text."), mcpSearch))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_journal", Module: tenancy.ModLedger, Action: tenancy.Create, Write: true,
		Description: "Post a balanced manual journal entry. Each line has an account (id or code) and either a debit or a credit. Total debits must equal total credits. Needs Notulen Pro."}, mcpCreateJournal))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "reverse_journal", Module: tenancy.ModLedger, Action: tenancy.Edit, Write: true,
		Description: "Reverse a manual journal entry by posting its mirror image, dated like the original unless a date is given. Needs Notulen Pro."}, mcpReverseJournal))
}

type mcpAsOf struct {
	AsOf            string `json:"as_of,omitempty" jsonschema:"Balance date YYYY-MM-DD; default today"`
	IncludeArchived bool   `json:"include_archived,omitempty"`
}

// MCPAccount is an account as agents see it.
type MCPAccount struct {
	ID       uuid.UUID       `json:"id"`
	Code     string          `json:"code"`
	Name     string          `json:"name"`
	NameEn   string          `json:"name_en,omitempty"`
	Category string          `json:"category"`
	IsHeader bool            `json:"is_header,omitempty"`
	Archived bool            `json:"archived,omitempty"`
	Balance  decimal.Decimal `json:"balance"`
}

func parseDate(field, v string, def time.Time) (time.Time, error) {
	if strings.TrimSpace(v) == "" {
		return def, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return t, httpjson.Invalid(map[string]string{field: "invalid_date"})
	}
	return t, nil
}

func today() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func mcpListAccounts(ctx context.Context, d *app.Deps, in mcpAsOf) (map[string]any, error) {
	b := tenancy.From(ctx)
	asOf, err := parseDate("as_of", in.AsOf, today())
	if err != nil {
		return nil, err
	}
	accts, err := sqlc.New(d.Pool).ListAccounts(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	bal, err := Balances(ctx, d.Pool, b.ID, nil, asOf)
	if err != nil {
		return nil, err
	}
	out := make([]MCPAccount, 0, len(accts))
	for _, a := range accts {
		if a.IsArchived && !in.IncludeArchived {
			continue
		}
		v := bal[a.ID]
		if !NormalDebit(a.Category) {
			v = v.Neg()
		}
		out = append(out, MCPAccount{ID: a.ID, Code: a.Code, Name: a.Name, NameEn: a.NameEn, Category: a.Category, IsHeader: a.IsHeader, Archived: a.IsArchived, Balance: v.Round(2)})
	}
	return map[string]any{"as_of": asOf.Format("2006-01-02"), "accounts": out}, nil
}

type mcpLedgerIn struct {
	AccountID   string `json:"account_id,omitempty" jsonschema:"Account id; or give account_code"`
	AccountCode string `json:"account_code,omitempty" jsonschema:"Account code, e.g. 1-1001"`
	From        string `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD; default first of this month"`
	To          string `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD; default end of this month"`
}

func resolveAccount(ctx context.Context, q dbx.Querier, id, code string) (sqlc.Account, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	if v, err := uuid.Parse(strings.TrimSpace(id)); err == nil {
		a, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: v})
		if err != nil {
			return a, httpjson.Invalid(map[string]string{"account_id": "not_found"})
		}
		return a, nil
	}
	if strings.TrimSpace(code) == "" {
		return sqlc.Account{}, httpjson.Invalid(map[string]string{"account_id": "required"})
	}
	a, err := qs.GetAccountByCode(ctx, sqlc.GetAccountByCodeParams{BusinessID: b.ID, Code: strings.TrimSpace(code)})
	if err != nil {
		return a, httpjson.Invalid(map[string]string{"account_code": "not_found"})
	}
	return a, nil
}

func monthRange() (time.Time, time.Time) {
	t := today()
	from := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return from, from.AddDate(0, 1, -1)
}

func mcpAccountLedger(ctx context.Context, d *app.Deps, in mcpLedgerIn) (map[string]any, error) {
	a, err := resolveAccount(ctx, d.Pool, in.AccountID, in.AccountCode)
	if err != nil {
		return nil, err
	}
	df, dt := monthRange()
	from, err := parseDate("from", in.From, df)
	if err != nil {
		return nil, err
	}
	to, err := parseDate("to", in.To, dt)
	if err != nil {
		return nil, err
	}
	opening, lines, err := AccountLedger(ctx, d.Pool, tenancy.From(ctx).ID, a.ID, from, to)
	if err != nil {
		return nil, err
	}
	if lines == nil {
		lines = []LedgerLine{}
	}
	return map[string]any{"account": map[string]any{"id": a.ID, "code": a.Code, "name": a.Name, "category": a.Category},
		"from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"), "opening_balance": opening, "lines": lines}, nil
}

type mcpListJournalsIn struct {
	From       string `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD; default first of this month"`
	To         string `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD; default end of this month"`
	SourceType string `json:"source_type,omitempty" jsonschema:"Only entries from this source, e.g. manual"`
	Limit      int    `json:"limit,omitempty" jsonschema:"1 to 200, default 50"`
	Offset     int    `json:"offset,omitempty"`
}

func mcpListJournals(ctx context.Context, d *app.Deps, in mcpListJournalsIn) (map[string]any, error) {
	df, dt := monthRange()
	from, err := parseDate("from", in.From, df)
	if err != nil {
		return nil, err
	}
	to, err := parseDate("to", in.To, dt)
	if err != nil {
		return nil, err
	}
	if in.Limit <= 0 || in.Limit > 200 {
		in.Limit = 50
	}
	p := sqlc.ListEntriesParams{BusinessID: tenancy.From(ctx).ID, From: from, To: to, Limit: int32(in.Limit), Offset: int32(max(in.Offset, 0))}
	if in.SourceType != "" {
		p.SourceType = &in.SourceType
	}
	rows, err := sqlc.New(d.Pool).ListEntries(ctx, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"), "journals": rows}, nil
}

type mcpJournalIn struct {
	ID     string `json:"id,omitempty" jsonschema:"Journal entry id"`
	Number string `json:"number,omitempty" jsonschema:"Journal number, if id is not known"`
}

func mcpGetJournal(ctx context.Context, d *app.Deps, in mcpJournalIn) (map[string]any, error) {
	b := tenancy.From(ctx)
	id, err := uuid.Parse(strings.TrimSpace(in.ID))
	if err != nil {
		if in.Number == "" {
			return nil, httpjson.Invalid(map[string]string{"id": "required"})
		}
		if err := d.Pool.QueryRow(ctx, `SELECT id FROM journal_entries WHERE business_id = $1 AND number = $2`, b.ID, strings.TrimSpace(in.Number)).Scan(&id); err != nil {
			return nil, httpjson.ErrNotFound
		}
	}
	q := sqlc.New(d.Pool)
	e, err := q.GetEntry(ctx, sqlc.GetEntryParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return nil, httpjson.ErrNotFound
	}
	lines, err := q.ListEntryLines(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"entry": e, "lines": lines}, nil
}

type mcpTBIn struct {
	AsOf string `json:"as_of,omitempty" jsonschema:"End date YYYY-MM-DD; default today"`
	From string `json:"from,omitempty" jsonschema:"Only movements from this date; default from the beginning"`
}

// TBRow is one trial balance line.
type TBRow struct {
	Code     string          `json:"code"`
	Name     string          `json:"name"`
	Category string          `json:"category"`
	Debit    decimal.Decimal `json:"debit"`
	Credit   decimal.Decimal `json:"credit"`
}

func mcpTrialBalance(ctx context.Context, d *app.Deps, in mcpTBIn) (map[string]any, error) {
	b := tenancy.From(ctx)
	asOf, err := parseDate("as_of", in.AsOf, today())
	if err != nil {
		return nil, err
	}
	var from *time.Time
	if in.From != "" {
		f, err := parseDate("from", in.From, time.Time{})
		if err != nil {
			return nil, err
		}
		from = &f
	}
	accts, err := sqlc.New(d.Pool).ListAccounts(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	bal, err := Balances(ctx, d.Pool, b.ID, from, asOf)
	if err != nil {
		return nil, err
	}
	rows := []TBRow{}
	td, tc := decimal.Zero, decimal.Zero
	for _, a := range accts {
		v, ok := bal[a.ID]
		if !ok || v.IsZero() {
			continue
		}
		r := TBRow{Code: a.Code, Name: a.Name, Category: a.Category, Debit: decimal.Zero, Credit: decimal.Zero}
		if v.IsPositive() {
			r.Debit = v.Round(2)
		} else {
			r.Credit = v.Neg().Round(2)
		}
		td, tc = td.Add(r.Debit), tc.Add(r.Credit)
		rows = append(rows, r)
	}
	return map[string]any{"as_of": asOf.Format("2006-01-02"), "rows": rows, "total_debit": td, "total_credit": tc}, nil
}

type mcpSearchIn struct {
	Query string `json:"query" jsonschema:"Text to find"`
	Limit int    `json:"limit,omitempty" jsonschema:"Max results per kind, default 20"`
}

func mcpSearch(ctx context.Context, d *app.Deps, in mcpSearchIn) (map[string]any, error) {
	b := tenancy.From(ctx)
	q := strings.TrimSpace(in.Query)
	if q == "" {
		return nil, httpjson.Invalid(map[string]string{"query": "required"})
	}
	if in.Limit <= 0 || in.Limit > 100 {
		in.Limit = 20
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	type acct struct {
		ID       uuid.UUID `json:"id"`
		Code     string    `json:"code"`
		Name     string    `json:"name"`
		Category string    `json:"category"`
	}
	rows, err := d.Pool.Query(ctx, `SELECT id, code, name, category FROM accounts WHERE business_id = $1
		AND (code ILIKE $2 OR name ILIKE $2 OR name_en ILIKE $2) ORDER BY code LIMIT $3`, b.ID, like, in.Limit)
	if err != nil {
		return nil, err
	}
	accts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[acct])
	if err != nil {
		return nil, err
	}
	type journal struct {
		ID           uuid.UUID `json:"id"`
		Number       string    `json:"number"`
		Date         time.Time `json:"date"`
		SourceType   string    `json:"source_type"`
		SourceNumber string    `json:"source_number"`
		Memo         string    `json:"memo"`
	}
	rows, err = d.Pool.Query(ctx, `SELECT id, number, date, source_type, source_number, memo FROM journal_entries WHERE business_id = $1
		AND (number ILIKE $2 OR memo ILIKE $2 OR source_number ILIKE $2) ORDER BY date DESC, created_at DESC LIMIT $3`, b.ID, like, in.Limit)
	if err != nil {
		return nil, err
	}
	journals, err := pgx.CollectRows(rows, pgx.RowToStructByPos[journal])
	if err != nil {
		return nil, err
	}
	return map[string]any{"accounts": accts, "journals": journals}, nil
}

type mcpJournalLine struct {
	AccountID   string `json:"account_id,omitempty" jsonschema:"Account id; or give account_code"`
	AccountCode string `json:"account_code,omitempty" jsonschema:"Account code, e.g. 1-1001"`
	Debit       string `json:"debit,omitempty" jsonschema:"Debit amount as a decimal string, e.g. 150000"`
	Credit      string `json:"credit,omitempty" jsonschema:"Credit amount as a decimal string"`
	Description string `json:"description,omitempty"`
}

type mcpCreateJournalIn struct {
	Date  string           `json:"date" jsonschema:"Journal date YYYY-MM-DD"`
	Memo  string           `json:"memo,omitempty"`
	Lines []mcpJournalLine `json:"lines" jsonschema:"At least two lines; debits must equal credits"`
}

func amount(field, v string) (decimal.Decimal, error) {
	if strings.TrimSpace(v) == "" {
		return decimal.Zero, nil
	}
	d, err := decimal.NewFromString(strings.TrimSpace(v))
	if err != nil {
		return d, httpjson.Invalid(map[string]string{field: "invalid_amount"})
	}
	return d, nil
}

func mcpCreateJournal(ctx context.Context, d *app.Deps, in mcpCreateJournalIn) (map[string]any, error) {
	date, err := time.Parse("2006-01-02", in.Date)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"date": "invalid_date"})
	}
	var id uuid.UUID
	var number string
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		req := make([]JournalLineReq, 0, len(in.Lines))
		for i, l := range in.Lines {
			a, err := resolveAccount(ctx, tx, l.AccountID, l.AccountCode)
			if err != nil {
				return err
			}
			dr, err := amount("lines."+itoa(i)+".debit", l.Debit)
			if err != nil {
				return err
			}
			cr, err := amount("lines."+itoa(i)+".credit", l.Credit)
			if err != nil {
				return err
			}
			req = append(req, JournalLineReq{AccountID: a.ID, Debit: dr, Credit: cr, Description: l.Description})
		}
		id, err = PostManual(ctx, tx, date, in.Memo, req)
		if err != nil {
			return err
		}
		e, err := sqlc.New(tx).GetEntry(ctx, sqlc.GetEntryParams{BusinessID: tenancy.From(ctx).ID, ID: id})
		number = e.Number
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "number": number}, nil
}

type mcpReverseIn struct {
	ID   string `json:"id" jsonschema:"Journal entry id"`
	Date string `json:"date,omitempty" jsonschema:"Reversal date YYYY-MM-DD; default the original date"`
}

func mcpReverseJournal(ctx context.Context, d *app.Deps, in mcpReverseIn) (map[string]any, error) {
	id, err := uuid.Parse(strings.TrimSpace(in.ID))
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"id": "required"})
	}
	var date *time.Time
	if in.Date != "" {
		t, err := parseDate("date", in.Date, time.Time{})
		if err != nil {
			return nil, err
		}
		date = &t
	}
	var rev uuid.UUID
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		rev, err = ReverseManual(ctx, tx, id, date)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": rev}, nil
}

func itoa(i int) string { return strconv.Itoa(i) }
