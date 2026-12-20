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
	"github.com/kugie-app/notulen/apps/api/internal/datex"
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
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_account", Module: tenancy.ModLedger, Action: tenancy.Create, Write: true,
		Description: "Add an account to the chart of accounts. code, name and category are required; the category cannot be changed later. Give a parent (id or code) to place it under a header account. Bank fields are for cash_bank accounts. Needs Notulen Pro."}, mcpCreateAccount))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_accounts", Module: tenancy.ModLedger, Action: tenancy.Create, Write: true,
		Description: "Add up to 200 accounts in one call, each with the same fields as create_account. A parent_code may name another account in the same call; parents are created first. All or nothing: if any account is invalid, none is created and the error names it (accounts.3.code). Needs Notulen Pro."}, mcpCreateAccounts))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "update_account", Module: tenancy.ModLedger, Action: tenancy.Edit, Write: true,
		Description: "Change an account found by id or code. Only the fields given change; every other field keeps its value. The category cannot change; use new_code to rename the code. Set is_archived true to archive the account (it can no longer be used in new entries; history is kept) or false to restore it. Needs Notulen Pro."}, mcpUpdateAccount))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "set_opening_balances", Module: tenancy.ModLedger, Action: tenancy.Edit, Write: true,
		Description: "Set the opening balances as of a date. This REPLACES the whole set: the previous opening balance entry (if any) is reversed and one new entry with exactly the lines given is posted, so include every account that has an opening balance, not just the changed ones. Each line has an account (id or code) and a debit or a credit. Customer receivables and supplier payables: give one line per unpaid invoice or bill, with contact_id, and optionally number, date and due_date; each becomes an open opening invoice or bill (so ar_ageing and ap_ageing show it and record_payment can settle it) instead of a journal line. The earlier opening invoices and bills are part of the set: one given again unchanged (same contact, number, amount and dates) is kept as it is, one left out is voided (refused if it was already paid). The response lists them under documents. Any debit/credit difference goes to Opening Balance Equity. Year-to-date income and expenses put here all land on the opening date, so a monthly P&L for that year shows them in one month. The date must be after the lock date. Needs Notulen Pro."}, mcpSetOpeningBalances))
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

// mcpAccountFields are the editable account fields. A nil field keeps its
// value on update.
type mcpAccountFields struct {
	Name              *string `json:"name,omitempty" jsonschema:"Account name (Indonesian)"`
	NameEn            *string `json:"name_en,omitempty" jsonschema:"English account name"`
	ParentID          *string `json:"parent_id,omitempty" jsonschema:"Parent header account id; empty string removes the parent"`
	ParentCode        *string `json:"parent_code,omitempty" jsonschema:"Parent header account code, instead of parent_id"`
	IsHeader          *bool   `json:"is_header,omitempty" jsonschema:"True for a header (grouping) account that takes no entries"`
	Description       *string `json:"description,omitempty"`
	BankName          *string `json:"bank_name,omitempty" jsonschema:"Bank name, for cash_bank accounts"`
	BankAccountNumber *string `json:"bank_account_number,omitempty"`
	BankAccountHolder *string `json:"bank_account_holder,omitempty"`
}

func (f mcpAccountFields) apply(ctx context.Context, q dbx.Querier, req *AccountRequest) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&req.Name, f.Name)
	set(&req.NameEn, f.NameEn)
	set(&req.Description, f.Description)
	set(&req.BankName, f.BankName)
	set(&req.BankAccountNumber, f.BankAccountNumber)
	set(&req.BankAccountHolder, f.BankAccountHolder)
	if f.IsHeader != nil {
		req.IsHeader = *f.IsHeader
	}
	switch {
	case f.ParentID != nil && strings.TrimSpace(*f.ParentID) != "":
		id, err := uuid.Parse(strings.TrimSpace(*f.ParentID))
		if err != nil {
			return httpjson.Invalid(map[string]string{"parent_id": "not_found"})
		}
		p, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: id})
		if err != nil {
			return httpjson.Invalid(map[string]string{"parent_id": "not_found"})
		}
		req.ParentID = &p.ID
	case f.ParentCode != nil && strings.TrimSpace(*f.ParentCode) != "":
		p, err := sqlc.New(q).GetAccountByCode(ctx, sqlc.GetAccountByCodeParams{BusinessID: tenancy.From(ctx).ID, Code: strings.TrimSpace(*f.ParentCode)})
		if err != nil {
			return httpjson.Invalid(map[string]string{"parent_code": "not_found"})
		}
		req.ParentID = &p.ID
	case f.ParentID != nil || f.ParentCode != nil:
		req.ParentID = nil
	}
	return nil
}

type mcpCreateAccountIn struct {
	Code     string `json:"code" jsonschema:"Account code, e.g. 1-1003"`
	Category string `json:"category" jsonschema:"One of: cash_bank, receivable, inventory, other_current_asset, fixed_asset, depreciation, other_asset, payable, credit_card, other_current_liability, long_term_liability, equity, revenue, other_income, cogs, expense, other_expense"`
	mcpAccountFields
}

func mcpCreateAccount(ctx context.Context, d *app.Deps, in mcpCreateAccountIn) (sqlc.Account, error) {
	var a sqlc.Account
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		req := AccountRequest{Code: in.Code, Category: strings.TrimSpace(in.Category)}
		if err := in.apply(ctx, tx, &req); err != nil {
			return err
		}
		var err error
		a, err = CreateAccount(ctx, tx, req)
		return err
	})
	return a, err
}

type mcpCreateAccountsIn struct {
	Accounts []mcpCreateAccountIn `json:"accounts" jsonschema:"1 to 200 accounts"`
}

func mcpCreateAccounts(ctx context.Context, d *app.Deps, in mcpCreateAccountsIn) (map[string]any, error) {
	if len(in.Accounts) == 0 || len(in.Accounts) > 200 {
		return nil, httpjson.Invalid(map[string]string{"accounts": "1_to_200"})
	}
	// Parents named in the batch go first; a cycle is left in input order
	// and fails on the parent lookup.
	inBatch := map[string]int{}
	for i, a := range in.Accounts {
		inBatch[strings.TrimSpace(a.Code)] = i
	}
	order, placed := make([]int, 0, len(in.Accounts)), map[int]bool{}
	var place func(i int, depth int)
	place = func(i, depth int) {
		if placed[i] || depth > len(in.Accounts) {
			return
		}
		if p := in.Accounts[i].ParentCode; p != nil {
			if j, ok := inBatch[strings.TrimSpace(*p)]; ok && j != i {
				place(j, depth+1)
			}
		}
		if !placed[i] {
			placed[i] = true
			order = append(order, i)
		}
	}
	for i := range in.Accounts {
		place(i, 0)
	}
	out := make([]sqlc.Account, len(in.Accounts))
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		for _, i := range order {
			x := in.Accounts[i]
			req := AccountRequest{Code: x.Code, Category: strings.TrimSpace(x.Category)}
			err := x.apply(ctx, tx, &req)
			if err == nil {
				out[i], err = CreateAccount(ctx, tx, req)
			}
			if err != nil {
				return httpjson.Prefix(err, "accounts."+itoa(i)+".")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": len(out), "accounts": out}, nil
}

type mcpUpdateAccountIn struct {
	ID         string  `json:"id,omitempty" jsonschema:"Account id; or give code"`
	Code       string  `json:"code,omitempty" jsonschema:"Current account code, to find the account"`
	NewCode    *string `json:"new_code,omitempty" jsonschema:"New account code"`
	IsArchived *bool   `json:"is_archived,omitempty" jsonschema:"True archives the account, false restores it"`
	mcpAccountFields
}

func mcpUpdateAccount(ctx context.Context, d *app.Deps, in mcpUpdateAccountIn) (sqlc.Account, error) {
	var a sqlc.Account
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		cur, err := resolveAccount(ctx, tx, in.ID, in.Code)
		if err != nil {
			return err
		}
		req := AccountRequestFrom(cur)
		if err := in.apply(ctx, tx, &req); err != nil {
			return err
		}
		if in.NewCode != nil && strings.TrimSpace(*in.NewCode) != "" {
			req.Code = *in.NewCode
		}
		if in.IsArchived != nil {
			req.IsArchived = *in.IsArchived
		}
		a, err = UpdateAccount(ctx, tx, cur.ID, req)
		return err
	})
	return a, err
}

type mcpOpeningLine struct {
	AccountID   string `json:"account_id,omitempty" jsonschema:"Account id; or give account_code"`
	AccountCode string `json:"account_code,omitempty" jsonschema:"Account code, e.g. 1-1001"`
	Debit       string `json:"debit,omitempty" jsonschema:"Debit balance as a decimal string"`
	Credit      string `json:"credit,omitempty" jsonschema:"Credit balance as a decimal string"`
	ContactID   string `json:"contact_id,omitempty" jsonschema:"Customer or supplier id. A debit on the customer's receivable account becomes an open opening invoice, a credit on the supplier's payable account an open opening bill: give one line per unpaid invoice or bill"`
	Number      string `json:"number,omitempty" jsonschema:"For a receivable or payable line with contact_id: the invoice or bill number it had before"`
	Date        string `json:"date,omitempty" jsonschema:"For a receivable or payable line with contact_id: the original invoice or bill date YYYY-MM-DD (default: the opening date)"`
	DueDate     string `json:"due_date,omitempty" jsonschema:"For a receivable or payable line with contact_id: its due date YYYY-MM-DD (default from the contact's payment terms)"`
}

type mcpOpeningIn struct {
	Date  string           `json:"date" jsonschema:"Opening balance date YYYY-MM-DD, usually the day before you start recording transactions"`
	Lines []mcpOpeningLine `json:"lines" jsonschema:"The complete set of opening balances; replaces any earlier set"`
}

func mcpSetOpeningBalances(ctx context.Context, d *app.Deps, in mcpOpeningIn) (map[string]any, error) {
	date, err := parseDate("date", in.Date, time.Time{})
	if err != nil {
		return nil, err
	}
	if date.IsZero() {
		return nil, httpjson.Invalid(map[string]string{"date": "required"})
	}
	b := tenancy.From(ctx)
	var id uuid.UUID
	var lines []sqlc.ListEntryLinesRow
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
			line := JournalLineReq{AccountID: a.ID, Debit: dr, Credit: cr, Number: l.Number}
			for _, dt := range []struct {
				field, v string
				to       *datex.Date
			}{{"date", l.Date, &line.Date}, {"due_date", l.DueDate, &line.DueDate}} {
				t, err := parseDate("lines."+itoa(i)+"."+dt.field, dt.v, time.Time{})
				if err != nil {
					return err
				}
				*dt.to = datex.Date{Time: t}
			}
			if v := strings.TrimSpace(l.ContactID); v != "" {
				cid, err := uuid.Parse(v)
				var ok bool
				if err == nil {
					err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contacts WHERE business_id = $1 AND id = $2)`, b.ID, cid).Scan(&ok)
					if err != nil {
						return err
					}
				}
				if !ok {
					return httpjson.Invalid(map[string]string{"lines." + itoa(i) + ".contact_id": "not_found"})
				}
				line.ContactID = &cid
			}
			req = append(req, line)
		}
		id, err = SetOpeningBalances(ctx, tx, date, req)
		if err != nil {
			return err
		}
		lines, err = sqlc.New(tx).ListEntryLines(ctx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	docs, err := OpeningDocuments(ctx, d.Pool)
	if err != nil {
		return nil, err
	}
	return map[string]any{"entry_id": id, "date": date.Format("2006-01-02"), "lines": lines, "documents": docs}, nil
}
