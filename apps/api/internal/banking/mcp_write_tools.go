package banking

import (
	"context"
	"encoding/base64"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/banking/statement"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxMCPStatementBytes caps a statement file an agent sends as base64
// (decoded size).
const MaxMCPStatementBytes = min(5<<20, MaxStatementBytes)

// MCP write tools for cash and bank: statement import, transfers and money
// received/spent. Each calls the same service function as its HTTP handler,
// so lock date, numbering, posting and audit are identical.
func init() {
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "list_statement_formats", Module: tenancy.ModBank, Action: tenancy.View,
		Description: "List the bank statement formats import_statement accepts (auto, the built-in bank layouts, custom) and each built-in layout's column mapping."},
		func(ctx context.Context, d *app.Deps, _ struct{}) (map[string]any, error) {
			return StatementFormats(), nil
		}))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "import_statement", Module: tenancy.ModBank, Action: tenancy.Create, Write: true,
		Description: "Import a bank statement file (CSV or XLSX, base64, max 5 MB) into a cash/bank account. format: " + strings.Join(statementFormatNames(), ", ") +
			" (default auto; see list_statement_formats); custom needs a mapping. Lines imported before are skipped, so overlapping files are safe. dry_run previews without saving. Then use list_unreconciled and categorize_statement_line. Needs Notulen Pro."},
		mcpImportStatement))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_bank_transfer", Module: tenancy.ModBank, Action: tenancy.Create, Write: true,
		Description: "Move money between two cash/bank accounts (e.g. bank to petty cash), optionally with a bank fee charged to the source account. Posts the journal and numbers it TRF/... Amounts are IDR decimal strings. Needs Notulen Pro."},
		mcpCreateTransfer))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_bank_transfer", Module: tenancy.ModBank, Action: tenancy.Delete, Write: true,
		Description: "Void a bank transfer: reverses its journal. Refused if a reconciled statement line is matched to it or its date is locked. Needs Notulen Pro."},
		mcpVoidTransfer))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_bank_transaction", Module: tenancy.ModBank, Action: tenancy.Create, Write: true,
		Description: "Record money received (kind receive, numbered BKM/...) into or money spent (kind spend, BKK/...) from a cash/bank account, split over one or more counter accounts (income, expense, equity...). Amounts are positive IDR decimal strings. Needs Notulen Pro."},
		mcpCreateTransaction))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "void_bank_transaction", Module: tenancy.ModBank, Action: tenancy.Delete, Write: true,
		Description: "Void a money received/spent transaction: reverses its journal. Refused if a reconciled statement line is matched to it or its date is locked. Needs Notulen Pro."},
		mcpVoidTransaction))
}

func statementFormatNames() []string {
	return append([]string{"auto"}, append(append([]string{}, statement.Formats...), "custom")...)
}

// StatementFormats is the body of GET /statement-formats.
func StatementFormats() map[string]any {
	return map[string]any{"formats": statementFormatNames(), "profiles": statement.Profiles}
}

// mcpAccount resolves a cash/bank or counter account given as an id or a code.
func mcpAccount(ctx context.Context, q dbx.Querier, v, field string) (uuid.UUID, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return uuid.Nil, httpjson.Invalid(map[string]string{field: "required"})
	}
	if id, err := uuid.Parse(v); err == nil {
		return id, nil
	}
	a, err := accountByCode(ctx, q, v, field)
	return a.ID, err
}

func mcpUUID(v, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(v))
	if err != nil {
		return id, httpjson.Invalid(map[string]string{field: "invalid"})
	}
	return id, nil
}

func mcpDate(v, field string) (datex.Date, error) {
	d, err := datex.Parse(strings.TrimSpace(v))
	if err != nil || d.IsZero() {
		return d, httpjson.Invalid(map[string]string{field: "invalid_date"})
	}
	return d, nil
}

func mcpAmount(v, field string, optional bool) (decimal.Decimal, error) {
	v = strings.TrimSpace(v)
	if v == "" && optional {
		return decimal.Zero, nil
	}
	d, err := decimal.NewFromString(v)
	if err != nil {
		return d, httpjson.Invalid(map[string]string{field: "invalid_amount"})
	}
	return d, nil
}

// decodeBase64 decodes standard or URL-safe base64, padded or not, with or
// without a data: URL prefix and line breaks, refusing more than max bytes.
func decodeBase64(s string, max int) ([]byte, error) {
	if i := strings.Index(s, ";base64,"); i >= 0 && strings.HasPrefix(s, "data:") {
		s = s[i+len(";base64,"):]
	}
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, s)
	raw := strings.TrimRight(s, "=")
	if raw == "" {
		return nil, httpjson.Invalid(map[string]string{"file": "required"})
	}
	if base64.RawStdEncoding.DecodedLen(len(raw)) > max {
		return nil, httpjson.Invalid(map[string]string{"file": "too_large"})
	}
	enc := base64.RawStdEncoding
	if strings.ContainsAny(raw, "-_") {
		enc = base64.RawURLEncoding
	}
	data, err := enc.DecodeString(raw)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{"file": "invalid_base64"})
	}
	return data, nil
}

type mcpFile struct {
	Name          string `json:"name" jsonschema:"File name with extension, e.g. mutasi-desember.csv"`
	ContentBase64 string `json:"content_base64" jsonschema:"File content, base64 encoded (max 5 MB decoded)"`
	ContentType   string `json:"content_type,omitempty" jsonschema:"MIME type, e.g. text/csv"`
}

type mcpImportStatementIn struct {
	BankAccountID string             `json:"bank_account_id" jsonschema:"Cash/bank account id or code (e.g. 1-1101)"`
	Format        string             `json:"format,omitempty" jsonschema:"auto (default), a bank layout from list_statement_formats, or custom"`
	Mapping       *statement.Mapping `json:"mapping,omitempty" jsonschema:"Column mapping for format custom (header texts or 1-based column numbers)"`
	Year          int                `json:"year,omitempty" jsonschema:"Year for statements whose dates have no year"`
	File          mcpFile            `json:"file"`
	DryRun        bool               `json:"dry_run,omitempty" jsonschema:"Only parse and show what would be imported"`
}

func mcpImportStatement(ctx context.Context, d *app.Deps, in mcpImportStatementIn) (any, error) {
	acct, err := mcpAccount(ctx, d.Pool, in.BankAccountID, "bank_account_id")
	if err != nil {
		return nil, err
	}
	name := path.Base(strings.TrimSpace(in.File.Name))
	if name == "" || name == "." || name == "/" {
		return nil, httpjson.Invalid(map[string]string{"name": "required"})
	}
	data, err := decodeBase64(in.File.ContentBase64, MaxMCPStatementBytes)
	if err != nil {
		return nil, err
	}
	imp := ImportInput{AccountID: acct, FileName: name, Data: data, Format: strings.TrimSpace(in.Format), Mapping: in.Mapping, Year: in.Year}
	if imp.Mapping != nil && imp.Format == "" {
		imp.Format = "custom"
	}
	if in.DryRun {
		return PreviewImport(ctx, d.Pool, imp)
	}
	return ImportStatement(ctx, d, imp, in.File.ContentType)
}

type mcpTransferIn struct {
	Date          string `json:"date" jsonschema:"YYYY-MM-DD"`
	FromAccountID string `json:"from_account_id" jsonschema:"Source cash/bank account id or code"`
	ToAccountID   string `json:"to_account_id" jsonschema:"Destination cash/bank account id or code"`
	Amount        string `json:"amount" jsonschema:"Amount received by the destination, IDR decimal string"`
	Fee           string `json:"fee,omitempty" jsonschema:"Bank fee taken from the source account, default 0"`
	FeeAccountID  string `json:"fee_account_id,omitempty" jsonschema:"Expense account id or code for the fee; default the bank charges account"`
	Memo          string `json:"memo,omitempty"`
}

func mcpCreateTransfer(ctx context.Context, d *app.Deps, in mcpTransferIn) (sqlc.BankTransfer, error) {
	var t sqlc.BankTransfer
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		var ti TransferInput
		var err error
		if ti.Date, err = mcpDate(in.Date, "date"); err != nil {
			return err
		}
		if ti.FromAccountID, err = mcpAccount(ctx, tx, in.FromAccountID, "from_account_id"); err != nil {
			return err
		}
		if ti.ToAccountID, err = mcpAccount(ctx, tx, in.ToAccountID, "to_account_id"); err != nil {
			return err
		}
		if ti.Amount, err = mcpAmount(in.Amount, "amount", false); err != nil {
			return err
		}
		if ti.Fee, err = mcpAmount(in.Fee, "fee", true); err != nil {
			return err
		}
		if strings.TrimSpace(in.FeeAccountID) != "" {
			id, err := mcpAccount(ctx, tx, in.FeeAccountID, "fee_account_id")
			if err != nil {
				return err
			}
			ti.FeeAccountID = &id
		}
		ti.Memo = in.Memo
		t, err = SaveTransfer(ctx, tx, nil, ti)
		return err
	})
	return t, err
}

type mcpIDIn struct {
	ID string `json:"id" jsonschema:"Document id"`
}

func mcpVoidTransfer(ctx context.Context, d *app.Deps, in mcpIDIn) (sqlc.BankTransfer, error) {
	id, err := mcpUUID(in.ID, "id")
	if err != nil {
		return sqlc.BankTransfer{}, err
	}
	if err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error { return VoidTransfer(ctx, tx, id) }); err != nil {
		return sqlc.BankTransfer{}, err
	}
	t, err := sqlc.New(d.Pool).GetBankTransfer(ctx, sqlc.GetBankTransferParams{BusinessID: tenancy.From(ctx).ID, ID: id})
	if err != nil {
		return t, httpjson.ErrNotFound
	}
	return t, nil
}

type mcpTxLineIn struct {
	AccountID   string `json:"account_id" jsonschema:"Counter account id or code (income, expense, equity...)"`
	Description string `json:"description,omitempty"`
	Amount      string `json:"amount" jsonschema:"Positive IDR decimal string"`
}

type mcpTxIn struct {
	Kind      string        `json:"kind" jsonschema:"receive (money in) or spend (money out)"`
	Date      string        `json:"date" jsonschema:"YYYY-MM-DD"`
	AccountID string        `json:"account_id" jsonschema:"Cash/bank account id or code the money goes into or out of"`
	ContactID string        `json:"contact_id,omitempty" jsonschema:"Optional contact id"`
	Memo      string        `json:"memo,omitempty"`
	Lines     []mcpTxLineIn `json:"lines" jsonschema:"One or more lines; the total is their sum"`
}

func mcpCreateTransaction(ctx context.Context, d *app.Deps, in mcpTxIn) (TxView, error) {
	var v TxView
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		ti := TxInput{Kind: strings.TrimSpace(in.Kind), Memo: in.Memo}
		var err error
		if ti.Date, err = mcpDate(in.Date, "date"); err != nil {
			return err
		}
		if ti.AccountID, err = mcpAccount(ctx, tx, in.AccountID, "account_id"); err != nil {
			return err
		}
		if strings.TrimSpace(in.ContactID) != "" {
			id, err := mcpUUID(in.ContactID, "contact_id")
			if err != nil {
				return err
			}
			ti.ContactID = &id
		}
		for i, l := range in.Lines {
			field := "lines." + strconv.Itoa(i)
			acct, err := mcpAccount(ctx, tx, l.AccountID, field+".account_id")
			if err != nil {
				return err
			}
			amt, err := mcpAmount(l.Amount, field+".amount", false)
			if err != nil {
				return err
			}
			ti.Lines = append(ti.Lines, TxLineInput{AccountID: acct, Description: l.Description, Amount: amt})
		}
		v, err = SaveTransaction(ctx, tx, nil, ti)
		return err
	})
	return v, err
}

func mcpVoidTransaction(ctx context.Context, d *app.Deps, in mcpIDIn) (TxView, error) {
	id, err := mcpUUID(in.ID, "id")
	if err != nil {
		return TxView{}, err
	}
	if err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error { return VoidTransaction(ctx, tx, id) }); err != nil {
		return TxView{}, err
	}
	return GetTransaction(ctx, d.Pool, id)
}
