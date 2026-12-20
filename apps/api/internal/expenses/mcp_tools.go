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
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "update_expense", Module: tenancy.ModExpenses, Action: tenancy.Edit, Write: true,
		Description: "Change an expense (by id or number) and repost it. Only the fields given change; everything else (taxes, PPh withheld and slips, " +
			"payment account, pay later, due date) stays as it is. contact_id \"\" removes the payee (not allowed on a pay-later expense). " +
			"lines patches existing lines by line_no (1-based) or line_id: account, description or amount; taxes are recomputed from the amounts. " +
			"Refused when the expense has payments, is void, or its old or new date is in a locked period. Needs Notulen Pro."}, mcpUpdate))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_expense", Module: tenancy.ModExpenses, Action: tenancy.Delete, Write: true,
		Description: "Void an expense by id or number: reverses its journal. Refused while it has live payments (void them first) and in a locked period. Needs Notulen Pro."}, mcpVoid))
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

// expenseID resolves an expense by id, or by number when id is empty.
func expenseID(ctx context.Context, q dbx.Querier, id, number string) (uuid.UUID, error) {
	if v := strings.TrimSpace(id); v != "" {
		u, err := uuid.Parse(v)
		if err != nil {
			return u, httpjson.Invalid(map[string]string{"id": "invalid"})
		}
		return u, nil
	}
	if strings.TrimSpace(number) == "" {
		return uuid.Nil, httpjson.Invalid(map[string]string{"id": "required"})
	}
	var u uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM expenses WHERE business_id = $1 AND number = $2`, tenancy.From(ctx).ID, strings.TrimSpace(number)).Scan(&u)
	if dbx.IsNoRows(err) {
		return u, httpjson.ErrNotFound
	}
	return u, err
}

type mcpRef struct {
	ID     string `json:"id,omitempty" jsonschema:"Expense id"`
	Number string `json:"number,omitempty" jsonschema:"Expense number, e.g. EXP/2026/12/0001, if id is not known"`
}

// mcpVoid does what the HTTP void handler does: Void in one transaction
// (Void owns the lock-date check, the payments rule and the audit entry).
func mcpVoid(ctx context.Context, d *app.Deps, in mcpRef) (View, error) {
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) (err error) {
		if id, err = expenseID(ctx, tx, in.ID, in.Number); err != nil {
			return err
		}
		return Void(ctx, tx, id)
	})
	if err != nil {
		return View{}, err
	}
	return Get(ctx, d.Pool, id)
}

// InputOf turns a stored expense back into the Input that reproduces it:
// same lines, amounts, taxes, effective PPN creditability, withholding
// slips, payment account or pay-later terms and due date, transaction code
// and memo. Attachments stay linked and are not part of it.
func InputOf(v View) Input {
	in := Input{
		Date: datex.Of(v.Date), ContactID: v.ContactID, PayLater: v.PayLater, PayFromAccountID: v.PayFromAccountID,
		PaymentMethod: v.PaymentMethod, PricesIncludeTax: v.PricesIncludeTax, TransactionCode: v.TransactionCode, Memo: v.Memo,
		Lines: make([]LineInput, 0, len(v.Lines)),
	}
	if v.DueDate != nil {
		in.DueDate = datex.Of(*v.DueDate)
	}
	terms := int(v.PaymentTermsDays)
	in.PaymentTermsDays = &terms
	for _, l := range v.Lines {
		creditable := l.PpnCreditable
		ids := append([]uuid.UUID{}, l.TaxIds...)
		in.Lines = append(in.Lines, LineInput{AccountID: l.AccountID, Description: l.Description, Amount: l.Amount, TaxIDs: ids, PPNCreditable: &creditable})
	}
	for _, w := range v.Withholdings {
		s := SlipInput{TaxID: w.TaxID, SlipNumber: w.SlipNumber}
		if w.SlipDate != nil {
			s.SlipDate = datex.Of(*w.SlipDate)
		}
		in.Slips = append(in.Slips, s)
	}
	return in
}

type mcpLinePatch struct {
	LineNo      int     `json:"line_no,omitempty" jsonschema:"Line number, 1-based, as in the expense; or give line_id"`
	LineID      string  `json:"line_id,omitempty" jsonschema:"Line id"`
	AccountID   string  `json:"account_id,omitempty" jsonschema:"New expense account id"`
	AccountCode string  `json:"account_code,omitempty" jsonschema:"New expense account code instead of account_id, e.g. 6-1002"`
	Description *string `json:"description,omitempty" jsonschema:"New line text"`
	Amount      string  `json:"amount,omitempty" jsonschema:"New line amount as a decimal string; taxes on the line are recomputed"`
}

type mcpUpdateIn struct {
	ID        string         `json:"id,omitempty" jsonschema:"Expense id"`
	Number    string         `json:"number,omitempty" jsonschema:"Expense number, if id is not known"`
	ContactID *string        `json:"contact_id,omitempty" jsonschema:"New payee contact id; empty string removes the payee; omit to keep it"`
	Date      string         `json:"date,omitempty" jsonschema:"New expense date YYYY-MM-DD; a pay-later due date moves with it"`
	Memo      *string        `json:"memo,omitempty" jsonschema:"New memo; omit to keep it"`
	Lines     []mcpLinePatch `json:"lines,omitempty" jsonschema:"Changes to existing lines; lines not named stay as they are"`
}

func mcpUpdate(ctx context.Context, d *app.Deps, in mcpUpdateIn) (View, error) {
	date, err := parseDate("date", in.Date, time.Time{})
	if err != nil {
		return View{}, err
	}
	var v View
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		id, err := expenseID(ctx, tx, in.ID, in.Number)
		if err != nil {
			return err
		}
		cur, err := Get(ctx, tx, id)
		if err != nil {
			return err
		}
		inp := InputOf(cur)
		if in.ContactID != nil {
			if s := strings.TrimSpace(*in.ContactID); s == "" {
				inp.ContactID = nil
			} else {
				c, err := uuid.Parse(s)
				if err != nil {
					return httpjson.Invalid(map[string]string{"contact_id": "invalid"})
				}
				inp.ContactID = &c
			}
		}
		if !date.IsZero() {
			if !inp.DueDate.IsZero() {
				inp.DueDate = datex.Of(inp.DueDate.AddDate(0, 0, int(date.Sub(inp.Date.Time).Hours()/24)))
			}
			inp.Date = datex.Of(date)
		}
		if in.Memo != nil {
			inp.Memo = *in.Memo
		}
		for i, p := range in.Lines {
			f := "lines." + strconv.Itoa(i)
			idx := -1
			if s := strings.TrimSpace(p.LineID); s != "" {
				lid, err := uuid.Parse(s)
				if err != nil {
					return httpjson.Invalid(map[string]string{f + ".line_id": "invalid"})
				}
				for j, l := range cur.Lines {
					if l.ID == lid {
						idx = j
					}
				}
			} else if p.LineNo > 0 {
				for j, l := range cur.Lines {
					if int(l.LineNo) == p.LineNo {
						idx = j
					}
				}
			} else {
				return httpjson.Invalid(map[string]string{f + ".line_no": "required"})
			}
			if idx < 0 {
				return httpjson.Invalid(map[string]string{f + ".line_no": "not_found"})
			}
			l := &inp.Lines[idx]
			if s := strings.TrimSpace(p.AccountID); s != "" {
				a, err := uuid.Parse(s)
				if err != nil {
					return httpjson.Invalid(map[string]string{f + ".account_id": "invalid"})
				}
				l.AccountID = a
			} else if strings.TrimSpace(p.AccountCode) != "" {
				if l.AccountID, err = accountByCode(ctx, tx, p.AccountCode, f+".account_code"); err != nil {
					return err
				}
			}
			if p.Description != nil {
				l.Description = *p.Description
			}
			if s := strings.TrimSpace(p.Amount); s != "" {
				amt, err := decimal.NewFromString(s)
				if err != nil {
					return httpjson.Invalid(map[string]string{f + ".amount": "invalid_amount"})
				}
				l.Amount = amt
			}
		}
		v, err = Save(ctx, tx, &id, inp)
		return err
	})
	return v, err
}
