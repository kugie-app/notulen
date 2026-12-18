package expenses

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

func init() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "list_expenses", Module: tenancy.ModExpenses, Action: tenancy.View,
		Description: "List expenses (biaya) between two dates, newest first. Filter by status (paid, unpaid, partial, open, void) or text. Amounts are IDR decimal strings."}, mcpList))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_expense", Module: tenancy.ModExpenses, Action: tenancy.Create, Write: true,
		Description: "Record an expense paid from a cash/bank/credit card account (pay_from_account_code) or paid later (pay_later with a payee). Each line has an expense account code, an amount and optional tax codes (e.g. PPN12, PPH23-KONSULTAN). Needs Notulen Pro."}, mcpCreate))
}

type mcpListIn struct {
	From   string `json:"from,omitempty" jsonschema:"Start date YYYY-MM-DD; default first of this month"`
	To     string `json:"to,omitempty" jsonschema:"End date YYYY-MM-DD; default today"`
	Status string `json:"status,omitempty" jsonschema:"paid, unpaid, partial, open (unpaid or partial) or void"`
	Query  string `json:"query,omitempty" jsonschema:"Text in the number, memo or payee name"`
	Limit  int    `json:"limit,omitempty" jsonschema:"1 to 200, default 50"`
}

func parseDate(field, v string, def time.Time) (time.Time, error) {
	if strings.TrimSpace(v) == "" {
		return def, nil
	}
	t, err := time.Parse(datex.Layout, strings.TrimSpace(v))
	if err != nil {
		return t, httpjson.Invalid(map[string]string{field: "invalid_date"})
	}
	return t, nil
}

func mcpList(ctx context.Context, d *app.Deps, in mcpListIn) (map[string]any, error) {
	today := wibToday(time.Now())
	from, err := parseDate("from", in.From, time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, err
	}
	to, err := parseDate("to", in.To, today)
	if err != nil {
		return nil, err
	}
	if in.Limit <= 0 || in.Limit > 200 {
		in.Limit = 50
	}
	rows, err := List(ctx, d.Pool, ListFilter{From: &from, To: &to, Status: in.Status, Query: in.Query, Limit: in.Limit})
	if err != nil {
		return nil, err
	}
	return map[string]any{"from": from.Format(datex.Layout), "to": to.Format(datex.Layout), "expenses": rows}, nil
}

type mcpLine struct {
	AccountCode string   `json:"account_code" jsonschema:"Expense account code, e.g. 6-1001"`
	Description string   `json:"description,omitempty"`
	Amount      string   `json:"amount" jsonschema:"Amount as a decimal string, e.g. 1500000"`
	TaxCodes    []string `json:"tax_codes,omitempty" jsonschema:"Tax master codes, e.g. PPN12 or PPH23-KONSULTAN"`
	NonCredit   bool     `json:"ppn_not_creditable,omitempty" jsonschema:"true when the PPN cannot be credited and is part of the cost"`
}

type mcpCreateIn struct {
	Date               string    `json:"date" jsonschema:"Expense date YYYY-MM-DD"`
	PayFromAccountCode string    `json:"pay_from_account_code,omitempty" jsonschema:"Cash, bank or credit card account code, e.g. 1-1101; omit with pay_later"`
	PayLater           bool      `json:"pay_later,omitempty" jsonschema:"Record as a payable to the payee"`
	DueDate            string    `json:"due_date,omitempty" jsonschema:"Due date for pay_later YYYY-MM-DD"`
	ContactID          string    `json:"contact_id,omitempty" jsonschema:"Payee contact id"`
	PricesIncludeTax   bool      `json:"prices_include_tax,omitempty"`
	Memo               string    `json:"memo,omitempty"`
	Lines              []mcpLine `json:"lines"`
}

func accountByCode(ctx context.Context, q dbx.Querier, code, field string) (uuid.UUID, error) {
	a, err := sqlc.New(q).GetAccountByCode(ctx, sqlc.GetAccountByCodeParams{BusinessID: tenancy.From(ctx).ID, Code: strings.TrimSpace(code)})
	if err != nil {
		return uuid.Nil, httpjson.Invalid(map[string]string{field: "not_found"})
	}
	return a.ID, nil
}

func mcpCreate(ctx context.Context, d *app.Deps, in mcpCreateIn) (map[string]any, error) {
	date, err := parseDate("date", in.Date, time.Time{})
	if err != nil || date.IsZero() {
		return nil, httpjson.Invalid(map[string]string{"date": "invalid_date"})
	}
	due, err := parseDate("due_date", in.DueDate, time.Time{})
	if err != nil {
		return nil, err
	}
	var v View
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		inp := Input{Date: datex.Of(date), PayLater: in.PayLater, PricesIncludeTax: in.PricesIncludeTax, Memo: in.Memo}
		if !due.IsZero() {
			inp.DueDate = datex.Of(due)
		}
		if in.ContactID != "" {
			id, err := uuid.Parse(in.ContactID)
			if err != nil {
				return httpjson.Invalid(map[string]string{"contact_id": "invalid"})
			}
			inp.ContactID = &id
		}
		if !in.PayLater {
			id, err := accountByCode(ctx, tx, in.PayFromAccountCode, "pay_from_account_code")
			if err != nil {
				return err
			}
			inp.PayFromAccountID = &id
		}
		for i, l := range in.Lines {
			f := "lines." + strconv.Itoa(i)
			acct, err := accountByCode(ctx, tx, l.AccountCode, f+".account_code")
			if err != nil {
				return err
			}
			amt, err := decimal.NewFromString(strings.TrimSpace(l.Amount))
			if err != nil {
				return httpjson.Invalid(map[string]string{f + ".amount": "invalid_amount"})
			}
			li := LineInput{AccountID: acct, Description: l.Description, Amount: amt, TaxIDs: []uuid.UUID{}}
			if l.NonCredit {
				no := false
				li.PPNCreditable = &no
			}
			for _, code := range l.TaxCodes {
				var id uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT id FROM taxes WHERE business_id = $1 AND code = $2`, tenancy.From(ctx).ID, strings.TrimSpace(code)).Scan(&id); err != nil {
					return httpjson.Invalid(map[string]string{f + ".tax_codes": "tax_not_found"})
				}
				li.TaxIDs = append(li.TaxIDs, id)
			}
			inp.Lines = append(inp.Lines, li)
		}
		v, err = Save(ctx, tx, nil, inp)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": v.ID, "number": v.Number, "total": v.Total, "withholding": v.Withholding, "amount_due": v.AmountDue, "status": v.Status}, nil
}
