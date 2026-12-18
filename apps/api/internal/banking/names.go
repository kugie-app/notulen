package banking

import (
	"context"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// names resolves contact and account display names for list rows.
type names struct {
	contacts map[uuid.UUID]string
	accounts map[uuid.UUID][2]string // code, name
}

func loadNames(ctx context.Context, q dbx.Querier, contactIDs, accountIDs []uuid.UUID) (names, error) {
	n := names{contacts: map[uuid.UUID]string{}, accounts: map[uuid.UUID][2]string{}}
	b := tenancy.From(ctx)
	if len(contactIDs) > 0 {
		rows, err := q.Query(ctx, `SELECT id, name FROM contacts WHERE business_id = $1 AND id = ANY($2)`, b.ID, contactIDs)
		if err != nil {
			return n, err
		}
		for rows.Next() {
			var id uuid.UUID
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return n, err
			}
			n.contacts[id] = name
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return n, err
		}
	}
	if len(accountIDs) > 0 {
		rows, err := q.Query(ctx, `SELECT id, code, name FROM accounts WHERE business_id = $1 AND id = ANY($2)`, b.ID, accountIDs)
		if err != nil {
			return n, err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var code, name string
			if err := rows.Scan(&id, &code, &name); err != nil {
				return n, err
			}
			n.accounts[id] = [2]string{code, name}
		}
		return n, rows.Err()
	}
	return n, nil
}

func (n names) contact(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return n.contacts[*id]
}

func (n names) account(id *uuid.UUID) (string, string) {
	if id == nil {
		return "", ""
	}
	a := n.accounts[*id]
	return a[0], a[1]
}

func ids(ps ...*uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, p := range ps {
		if p != nil && *p != uuid.Nil {
			out = append(out, *p)
		}
	}
	return out
}

// GiroRow is a received giro with display names.
type GiroRow struct {
	sqlc.GiroReceivable
	ContactName        string `json:"contact_name"`
	CounterAccountCode string `json:"counter_account_code"`
	CounterAccountName string `json:"counter_account_name"`
	DepositAccountCode string `json:"deposit_account_code"`
	DepositAccountName string `json:"deposit_account_name"`
}

// TransactionRow is a bank transaction with display names.
type TransactionRow struct {
	sqlc.BankTransaction
	ContactName string `json:"contact_name"`
	AccountCode string `json:"account_code"`
	AccountName string `json:"account_name"`
}

// RuleRow is a bank rule with display names.
type RuleRow struct {
	sqlc.BankRule
	ContactName       string `json:"contact_name"`
	BankAccountCode   string `json:"bank_account_code"`
	BankAccountName   string `json:"bank_account_name"`
	TargetAccountCode string `json:"target_account_code"`
	TargetAccountName string `json:"target_account_name"`
}

func giroRows(ctx context.Context, q dbx.Querier, in []sqlc.GiroReceivable) ([]GiroRow, error) {
	var cs, as []uuid.UUID
	for i := range in {
		g := &in[i]
		cs = append(cs, ids(g.ContactID)...)
		as = append(as, ids(&g.CounterAccountID, g.DepositAccountID)...)
	}
	n, err := loadNames(ctx, q, cs, as)
	if err != nil {
		return nil, err
	}
	out := make([]GiroRow, len(in))
	for i, g := range in {
		r := GiroRow{GiroReceivable: g, ContactName: n.contact(g.ContactID)}
		r.CounterAccountCode, r.CounterAccountName = n.account(&in[i].CounterAccountID)
		r.DepositAccountCode, r.DepositAccountName = n.account(g.DepositAccountID)
		out[i] = r
	}
	return out, nil
}

func transactionRows(ctx context.Context, q dbx.Querier, in []sqlc.BankTransaction) ([]TransactionRow, error) {
	var cs, as []uuid.UUID
	for i := range in {
		cs = append(cs, ids(in[i].ContactID)...)
		as = append(as, in[i].AccountID)
	}
	n, err := loadNames(ctx, q, cs, as)
	if err != nil {
		return nil, err
	}
	out := make([]TransactionRow, len(in))
	for i, t := range in {
		r := TransactionRow{BankTransaction: t, ContactName: n.contact(t.ContactID)}
		r.AccountCode, r.AccountName = n.account(&in[i].AccountID)
		out[i] = r
	}
	return out, nil
}

func ruleRows(ctx context.Context, q dbx.Querier, in []sqlc.BankRule) ([]RuleRow, error) {
	var cs, as []uuid.UUID
	for i := range in {
		cs = append(cs, ids(in[i].ContactID)...)
		as = append(as, ids(in[i].BankAccountID, &in[i].TargetAccountID)...)
	}
	n, err := loadNames(ctx, q, cs, as)
	if err != nil {
		return nil, err
	}
	out := make([]RuleRow, len(in))
	for i, x := range in {
		r := RuleRow{BankRule: x, ContactName: n.contact(x.ContactID)}
		r.BankAccountCode, r.BankAccountName = n.account(x.BankAccountID)
		r.TargetAccountCode, r.TargetAccountName = n.account(&in[i].TargetAccountID)
		out[i] = r
	}
	return out, nil
}
