package banking

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "list_unreconciled", Module: tenancy.ModBank, Action: tenancy.View,
		Description: "List imported bank statement lines that are not matched yet, per bank account, with Notulen's match suggestions (book entries with the same amount within 3 days, an open invoice, bill or expense it pays, or a matching rule). Amounts are IDR decimal strings: money in positive, money out negative."}, mcpUnreconciled))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "categorize_statement_line", Module: tenancy.ModBank, Action: tenancy.Create, Write: true,
		Description: "Settle one unmatched bank statement line: action 'create' posts money received/spent to account_code (or a transfer with kind 'transfer'), 'payment' records it as a payment of the open document_type and document_id of a payment suggestion, 'rule' applies a matching rule, 'match' links it to journal_line_ids, 'ignore' skips it. Needs Notulen Pro."}, mcpCategorize))
}

type mcpUnreconciledIn struct {
	AccountCode string `json:"account_code,omitempty" jsonschema:"Only this cash/bank account (code, e.g. 1-1101)"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Max lines per account, default 50"`
}

func accountByCode(ctx context.Context, q dbx.Querier, code, field string) (sqlc.Account, error) {
	a, err := sqlc.New(q).GetAccountByCode(ctx, sqlc.GetAccountByCodeParams{BusinessID: tenancy.From(ctx).ID, Code: strings.TrimSpace(code)})
	if err != nil {
		return a, httpjson.Invalid(map[string]string{field: "not_found"})
	}
	return a, nil
}

func mcpUnreconciled(ctx context.Context, d *app.Deps, in mcpUnreconciledIn) (map[string]any, error) {
	b := tenancy.From(ctx)
	if in.Limit <= 0 || in.Limit > 500 {
		in.Limit = 50
	}
	var ids []uuid.UUID
	if in.AccountCode != "" {
		a, err := accountByCode(ctx, d.Pool, in.AccountCode, "account_code")
		if err != nil {
			return nil, err
		}
		ids = []uuid.UUID{a.ID}
	} else {
		rows, err := d.Pool.Query(ctx, `SELECT DISTINCT account_id FROM bank_statement_lines WHERE business_id = $1 AND status = 'unmatched'`, b.ID)
		if err != nil {
			return nil, err
		}
		if ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return nil, err
		}
	}
	type acct struct {
		AccountID uuid.UUID  `json:"account_id"`
		Code      string     `json:"code"`
		Name      string     `json:"name"`
		Lines     []LineView `json:"lines"`
	}
	out := []acct{}
	for _, id := range ids {
		a, err := BankAccount(ctx, d.Pool, id, "account_id")
		if err != nil {
			continue
		}
		lines, err := ListLines(ctx, d.Pool, LineFilter{AccountID: id, Status: "unmatched", Limit: in.Limit})
		if err != nil {
			return nil, err
		}
		out = append(out, acct{AccountID: id, Code: a.Code, Name: a.Name, Lines: lines})
	}
	return map[string]any{"accounts": out}, nil
}

type mcpCategorizeIn struct {
	LineID         string   `json:"line_id" jsonschema:"Statement line id"`
	Action         string   `json:"action" jsonschema:"create, payment, rule, match or ignore"`
	Kind           string   `json:"kind,omitempty" jsonschema:"For create: transaction (default) or transfer"`
	AccountCode    string   `json:"account_code,omitempty" jsonschema:"For create: the counter account code (expense, income, receivable...) or, for a transfer, the other cash/bank account"`
	ContactID      string   `json:"contact_id,omitempty"`
	Description    string   `json:"description,omitempty"`
	DocumentType   string   `json:"document_type,omitempty" jsonschema:"For payment: sales_invoice, purchase_bill or expense"`
	DocumentID     string   `json:"document_id,omitempty" jsonschema:"For payment: the document paid"`
	RuleID         string   `json:"rule_id,omitempty" jsonschema:"For rule: the rule to apply"`
	JournalLineIDs []string `json:"journal_line_ids,omitempty" jsonschema:"For match: book line ids whose total equals the statement amount"`
}

func mcpCategorize(ctx context.Context, d *app.Deps, in mcpCategorizeIn) (any, error) {
	id, err := uuid.Parse(strings.TrimSpace(in.LineID))
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"line_id": "invalid"})
	}
	var out any
	err = dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		switch in.Action {
		case "ignore":
			l, err := SetIgnored(ctx, tx, id, true)
			out = l
			return err
		case "match":
			var jl []uuid.UUID
			for _, s := range in.JournalLineIDs {
				v, err := uuid.Parse(s)
				if err != nil {
					return httpjson.Invalid(map[string]string{"journal_line_ids": "invalid"})
				}
				jl = append(jl, v)
			}
			if err := Match(ctx, tx, []uuid.UUID{id}, jl); err != nil {
				return err
			}
			out = map[string]any{"id": id, "status": "matched"}
			return nil
		case "payment":
			doc, err := uuid.Parse(strings.TrimSpace(in.DocumentID))
			if err != nil {
				return httpjson.Invalid(map[string]string{"document_id": "invalid"})
			}
			v, err := CreateFromLine(ctx, tx, id, CreateInput{Kind: "payment", Description: in.Description, DocumentType: in.DocumentType, DocumentID: &doc})
			out = v
			return err
		case "create", "rule":
			ci := CreateInput{Kind: in.Kind, Description: in.Description}
			if in.Action == "rule" {
				v, err := uuid.Parse(in.RuleID)
				if err != nil {
					return httpjson.Invalid(map[string]string{"rule_id": "invalid"})
				}
				ci.RuleID = &v
			} else {
				a, err := accountByCode(ctx, tx, in.AccountCode, "account_code")
				if err != nil {
					return err
				}
				ci.AccountID = &a.ID
			}
			if in.ContactID != "" {
				v, err := uuid.Parse(in.ContactID)
				if err != nil {
					return httpjson.Invalid(map[string]string{"contact_id": "invalid"})
				}
				ci.ContactID = &v
			}
			v, err := CreateFromLine(ctx, tx, id, ci)
			out = v
			return err
		}
		return httpjson.Invalid(map[string]string{"action": "invalid"})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
