package reimbursements

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() { app.OnBusinessCreated("reimbursements", EnsureSetup) }

var defaultCategories = []struct{ name, code string }{
	{"Transportasi", "6-1004"},
	{"Makan dan hiburan", "6-1008"},
	{"Pemasaran", "6-1006"},
	{"Pemeliharaan", "6-1009"},
	{"Perlengkapan", "6-1005"},
	{"Lainnya", "6-1099"},
}

// EnsureSetup gives a business the payable account and starting categories.
// New businesses get them at sign-up; ones created before this feature, or
// restored from an older export, on first use. It changes nothing when they
// exist, so a business's own choices stay.
func EnsureSetup(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	var mapped, categories bool
	check := func() error {
		return q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM account_mappings WHERE business_id = $1 AND key = 'employee_payable'),
			EXISTS (SELECT 1 FROM expense_categories WHERE business_id = $1)`, businessID).Scan(&mapped, &categories)
	}
	if err := check(); err != nil || (mapped && categories) {
		return err
	}
	// Two first uses at once must not both create them.
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('reimbursements_setup' || $1::text, 0))`, businessID); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	if !mapped {
		var acct uuid.UUID
		err := q.QueryRow(ctx, `
			INSERT INTO accounts (business_id, code, name, name_en, category, parent_id)
			SELECT $1, c.code, 'Utang Reimburse Karyawan', 'Employee Reimbursements Payable', 'other_current_liability',
				(SELECT id FROM accounts WHERE business_id = $1 AND code = '2-0000' AND is_header)
			FROM (SELECT '2-14' || lpad(n::text, 2, '0') AS code FROM generate_series(1, 99) n) c
			WHERE NOT EXISTS (SELECT 1 FROM accounts a WHERE a.business_id = $1 AND a.code = c.code)
			ORDER BY c.code LIMIT 1 RETURNING id`, businessID).Scan(&acct)
		if err != nil {
			return err
		}
		if err := sqlc.New(q).UpsertMapping(ctx, sqlc.UpsertMappingParams{BusinessID: businessID, Key: "employee_payable", AccountID: acct}); err != nil {
			return err
		}
	}
	if !categories {
		for i, c := range defaultCategories {
			// A changed chart may lack the code: use the default expense account, or skip.
			if _, err := q.Exec(ctx, `INSERT INTO expense_categories (business_id, name, account_id, position)
				SELECT $1, $2, a.id, $4 FROM accounts a LEFT JOIN account_mappings m ON m.business_id = $1 AND m.key = 'expense_default' AND m.account_id = a.id
				WHERE a.business_id = $1 AND NOT a.is_header AND NOT a.is_archived AND ((a.code = $3 AND a.category = 'expense') OR m.key IS NOT NULL)
				ORDER BY (a.code = $3) DESC LIMIT 1`, businessID, c.name, c.code, i+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// CheckAccount validates an account a request may be spent on.
func CheckAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, field string) error {
	a, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: id})
	switch {
	case dbx.IsNoRows(err):
		return httpjson.Invalid(map[string]string{field: "not_found"})
	case err != nil:
		return err
	case a.IsHeader || a.IsArchived:
		return httpjson.Invalid(map[string]string{field: "header_or_archived"})
	}
	switch a.Category {
	case "expense", "other_expense", "cogs", "other_current_asset", "fixed_asset", "other_asset":
		return nil
	}
	return httpjson.Invalid(map[string]string{field: "wrong_account_category"})
}

// Category is what an employee picks. AccountID is left out for members who
// may not see expenses.
type Category struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	AccountID   *uuid.UUID `json:"account_id,omitempty"`
	AccountCode string     `json:"account_code,omitempty"`
	AccountName string     `json:"account_name,omitempty"`
}

// Categories lists what employees pick from, with accounts when asked.
func Categories(ctx context.Context, q dbx.Querier, withAccounts bool) ([]Category, error) {
	rows, err := q.Query(ctx, `SELECT c.id, c.name, a.id, a.code, a.name FROM expense_categories c JOIN accounts a ON a.id = c.account_id
		WHERE c.business_id = $1 AND c.archived_at IS NULL ORDER BY c.position, lower(c.name)`, tenancy.From(ctx).ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.AccountID, &c.AccountCode, &c.AccountName); err != nil {
			return nil, err
		}
		if !withAccounts {
			c.AccountID, c.AccountCode, c.AccountName = nil, "", ""
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCategory creates (id nil) or changes a category. Requests already sent
// keep the account they had.
func SaveCategory(ctx context.Context, q dbx.Querier, id *uuid.UUID, name string, accountID uuid.UUID) error {
	b := tenancy.From(ctx)
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return httpjson.Invalid(map[string]string{"name": "required"})
	}
	if err := CheckAccount(ctx, q, accountID, "account_id"); err != nil {
		return err
	}
	var got uuid.UUID
	var err error
	action := "create"
	if id == nil {
		err = q.QueryRow(ctx, `INSERT INTO expense_categories (business_id, name, account_id, position)
			SELECT $1, $2, $3, COALESCE(max(position), 0) + 1 FROM expense_categories WHERE business_id = $1 RETURNING id`, b.ID, name, accountID).Scan(&got)
	} else {
		action = "update"
		err = q.QueryRow(ctx, `UPDATE expense_categories SET name = $3, account_id = $4, updated_at = now() WHERE business_id = $1 AND id = $2 AND archived_at IS NULL RETURNING id`,
			b.ID, *id, name, accountID).Scan(&got)
	}
	switch {
	case dbx.IsUniqueViolation(err):
		return httpjson.Invalid(map[string]string{"name": "taken"})
	case dbx.IsNoRows(err):
		return httpjson.ErrNotFound
	case err != nil:
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: "expense_category", EntityID: got, Summary: name})
}

// ArchiveCategory hides a category from new requests.
func ArchiveCategory(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	var name string
	err := q.QueryRow(ctx, `UPDATE expense_categories SET archived_at = now() WHERE business_id = $1 AND id = $2 AND archived_at IS NULL RETURNING name`, tenancy.From(ctx).ID, id).Scan(&name)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: "expense_category", EntityID: id, Summary: name})
}

// Payout is the bank account a member is paid back to.
type Payout struct {
	Bank        string `json:"bank"`
	Account     string `json:"account"`
	AccountName string `json:"account_name"`
}

func getPayout(ctx context.Context, q dbx.Querier, userID uuid.UUID) (Payout, error) {
	var p Payout
	err := q.QueryRow(ctx, `SELECT payout_bank, payout_account, payout_account_name FROM memberships WHERE business_id = $1 AND user_id = $2`,
		tenancy.From(ctx).ID, userID).Scan(&p.Bank, &p.Account, &p.AccountName)
	if dbx.IsNoRows(err) { // left the business
		return p, nil
	}
	return p, err
}

// SetPayout saves the caller's own bank account.
func SetPayout(ctx context.Context, q dbx.Querier, p Payout) error {
	b := tenancy.From(ctx)
	p.Bank, p.Account, p.AccountName = strings.TrimSpace(p.Bank), strings.TrimSpace(p.Account), strings.TrimSpace(p.AccountName)
	f := map[string]string{}
	if len(p.Bank) > 60 {
		f["bank"] = "too_long"
	}
	if len(p.Account) > 40 || strings.Trim(p.Account, "0123456789 -") != "" {
		f["account"] = "invalid"
	}
	if len(p.AccountName) > 100 {
		f["account_name"] = "too_long"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	var id uuid.UUID
	if err := q.QueryRow(ctx, `UPDATE memberships SET payout_bank = $3, payout_account = $4, payout_account_name = $5, updated_at = now()
		WHERE business_id = $1 AND user_id = $2 RETURNING id`, b.ID, b.UserID, p.Bank, p.Account, p.AccountName).Scan(&id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "membership", EntityID: id, Summary: "Rekening reimburse"})
}
