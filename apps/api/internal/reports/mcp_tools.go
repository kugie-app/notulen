package reports

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MCP tools for the financial reports (PRO-2017). Each returns the same
// report JSON as GET /reports/... with format=json: title block, columns,
// rows, totals and a meta object with the key figures. Amounts are IDR
// decimal strings, dates YYYY-MM-DD. All are read-only and need
// reports:view, like the HTTP routes.

func init() {
	read := func(name, desc string) app.MCPTool {
		return app.MCPTool{Name: name, Description: desc, Module: tenancy.ModReports, Action: tenancy.View}
	}
	app.RegisterMCPTool(app.MCPToolOf(read("profit_loss",
		"Profit and loss statement (laba rugi) for a date range; default this month. For \"profit this year\" pass from = the fiscal year start (e.g. 2026-01-01) and to = today. "+
			"Amounts are IDR decimal strings, each account in its normal direction. meta has one value per column: revenue, cogs, gross_profit, operating_expenses, operating_profit, other_income, other_expense, net_profit, and ranges ([from, to] per column). "+
			"Optional monthly columns or comparison with previous periods/years (column 0 is always the requested range). Year-end closing entries are excluded."), mcpProfitLoss))
	app.RegisterMCPTool(app.MCPToolOf(read("balance_sheet",
		"Balance sheet (neraca) as of a date; default today. Amounts are IDR decimal strings, each account in its normal direction (a contra balance is negative). "+
			"Equity includes computed lines for earlier unclosed years' earnings and current year earnings. meta has per-column totals (e.g. total_assets) and balanced (true when assets = liabilities + equity in every column). "+
			"Optional monthly columns or comparison with earlier dates (column 0 is always as_of)."), mcpBalanceSheet))
	app.RegisterMCPTool(app.MCPToolOf(read("cash_flow",
		"Cash flow statement (arus kas, indirect method) for a date range; default this month. Sections: operating (net profit adjusted for depreciation and working capital), investing, financing; they add up to the change in cash and bank balances. "+
			"Amounts are IDR decimal strings; meta reconciles is true when opening cash + net change = closing cash."), mcpCashFlow))
	app.RegisterMCPTool(app.MCPToolOf(read("general_ledger",
		"General ledger (buku besar) for a date range; default this month. Per account: opening balance, every journal line with a running balance, and the closing balance, in the account's normal direction. "+
			"Filter to some accounts by id or code; without a filter only accounts with activity or a balance are listed. Amounts are IDR decimal strings; meta accounts has opening, debit, credit and closing per account. Fails with too_many_lines on very large ranges: narrow the dates or filter accounts."), mcpGeneralLedger))
}

type mcpProfitLossIn struct {
	From         string `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD; default the first day of this month"`
	To           string `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD (inclusive); default the last day of from's month"`
	Columns      string `json:"columns,omitempty" jsonschema:"Set to monthly for one column per month of the range (at most 24); cannot be combined with compare"`
	Compare      string `json:"compare,omitempty" jsonschema:"Add comparison columns: previous_period (the same length just before) or previous_year (the same range a year earlier); default none"`
	CompareCount int    `json:"compare_count,omitempty" jsonschema:"How many comparison columns, 1 to 12; default 1"`
	ShowZero     bool   `json:"show_zero,omitempty" jsonschema:"Also list accounts whose amounts are all zero; default false"`
	Lang         string `json:"lang,omitempty" jsonschema:"Report language: id (Indonesian) or en (English); default the business's language"`
}

func compareOf(columns, mode string, count int) (Compare, error) {
	if count == 0 {
		count = 1
	}
	switch columns {
	case "", "monthly":
	default:
		return Compare{}, httpjson.Invalid(map[string]string{"columns": "invalid"})
	}
	c := Compare{Mode: mode, Count: count, Monthly: columns == "monthly"}
	return c, c.validate()
}

func mcpProfitLoss(ctx context.Context, d *app.Deps, in mcpProfitLossIn) (*export.Report, error) {
	from, to, err := rangeArgs(in.From, in.To)
	if err != nil {
		return nil, err
	}
	cmp, err := compareOf(in.Columns, in.Compare, in.CompareCount)
	if err != nil {
		return nil, err
	}
	return ProfitLoss(ctx, d.Pool, ProfitLossOptions{From: from, To: to, Compare: cmp, ShowZero: in.ShowZero, Lang: in.Lang})
}

type mcpBalanceSheetIn struct {
	AsOf         string `json:"as_of,omitempty" jsonschema:"Balance date YYYY-MM-DD; default today"`
	From         string `json:"from,omitempty" jsonschema:"With columns=monthly: the first month YYYY-MM-DD; default the fiscal year start of as_of"`
	Columns      string `json:"columns,omitempty" jsonschema:"Set to monthly for one column per month end up to as_of (at most 24); cannot be combined with compare"`
	Compare      string `json:"compare,omitempty" jsonschema:"Add comparison columns: previous_period (one month earlier each) or previous_year (one year earlier each); default none"`
	CompareCount int    `json:"compare_count,omitempty" jsonschema:"How many comparison columns, 1 to 12; default 1"`
	ShowZero     bool   `json:"show_zero,omitempty" jsonschema:"Also list accounts whose amounts are all zero; default false"`
	Lang         string `json:"lang,omitempty" jsonschema:"Report language: id (Indonesian) or en (English); default the business's language"`
}

func mcpBalanceSheet(ctx context.Context, d *app.Deps, in mcpBalanceSheetIn) (*export.Report, error) {
	asOf, err := dateArg("as_of", in.AsOf, today())
	if err != nil {
		return nil, err
	}
	cmp, err := compareOf(in.Columns, in.Compare, in.CompareCount)
	if err != nil {
		return nil, err
	}
	o := BalanceSheetOptions{AsOf: asOf, Compare: cmp, ShowZero: in.ShowZero, Lang: in.Lang}
	if strings.TrimSpace(in.From) != "" {
		f, err := dateArg("from", in.From, asOf)
		if err != nil {
			return nil, err
		}
		if f.After(asOf) {
			return nil, httpjson.Invalid(map[string]string{"from": "after_as_of"})
		}
		o.From = &f
	}
	return BalanceSheet(ctx, d.Pool, o)
}

type mcpRangeIn struct {
	From string `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD; default the first day of this month"`
	To   string `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD (inclusive); default the last day of from's month"`
	Lang string `json:"lang,omitempty" jsonschema:"Report language: id (Indonesian) or en (English); default the business's language"`
}

func mcpCashFlow(ctx context.Context, d *app.Deps, in mcpRangeIn) (*export.Report, error) {
	from, to, err := rangeArgs(in.From, in.To)
	if err != nil {
		return nil, err
	}
	return CashFlow(ctx, d.Pool, CashFlowOptions{From: from, To: to, Lang: in.Lang})
}

type mcpGeneralLedgerIn struct {
	From         string   `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD; default the first day of this month"`
	To           string   `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD (inclusive); default the last day of from's month"`
	AccountIDs   []string `json:"account_ids,omitempty" jsonschema:"Only these accounts, by id; default all accounts with activity or a balance"`
	AccountCodes []string `json:"account_codes,omitempty" jsonschema:"Only these accounts, by code (e.g. 1-1101); combined with account_ids"`
	Lang         string   `json:"lang,omitempty" jsonschema:"Report language: id (Indonesian) or en (English); default the business's language"`
}

func mcpGeneralLedger(ctx context.Context, d *app.Deps, in mcpGeneralLedgerIn) (*export.Report, error) {
	from, to, err := rangeArgs(in.From, in.To)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, v := range in.AccountIDs {
		id, err := uuid.Parse(strings.TrimSpace(v))
		if err != nil {
			return nil, httpjson.Invalid(map[string]string{"account_ids": "invalid_id"})
		}
		ids = append(ids, id)
	}
	if len(in.AccountCodes) > 0 {
		accts, err := sqlc.New(d.Pool).ListAccounts(ctx, tenancy.From(ctx).ID)
		if err != nil {
			return nil, err
		}
		byCode := map[string]uuid.UUID{}
		for _, a := range accts {
			byCode[a.Code] = a.ID
		}
		for _, c := range in.AccountCodes {
			id, ok := byCode[strings.TrimSpace(c)]
			if !ok {
				return nil, httpjson.Invalid(map[string]string{"account_codes": "not_found"})
			}
			ids = append(ids, id)
		}
	}
	return GeneralLedger(ctx, d.Pool, GeneralLedgerOptions{From: from, To: to, AccountIDs: ids, Lang: in.Lang})
}
