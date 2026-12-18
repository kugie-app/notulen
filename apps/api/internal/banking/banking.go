// Package banking is cash and bank (PRO-2002): transfers between cash and
// bank accounts (TRF), money received (BKM) and money spent (BKK) against any
// counter accounts, the register of cheques and bilyet giro received, bank
// statement import (CSV/XLSX, see package statement) and reconciliation.
//
// Postings:
//
//	transfer (bank_transfer):  Dr to / Cr from; fee Dr bank charges / Cr from
//	receive  (bank_receive):   Dr bank / Cr each line's account
//	spend    (bank_spend):     Dr each line's account / Cr bank
//	giro received (giro):      Dr giro receivable / Cr counter account (AR)
//	giro cleared (giro_clearing): Dr bank / Cr giro receivable
//
// Reconciliation never touches journal_lines (they are immutable): statement
// line links live in bank_statement_matches and cleared lines of a session in
// bank_reconciliation_lines.
package banking

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/numbering"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Source types posted by this package.
const (
	SourceTransfer     = "bank_transfer"
	SourceReceive      = "bank_receive"
	SourceSpend        = "bank_spend"
	SourceGiro         = "giro"
	SourceGiroClearing = "giro_clearing"
)

// BankAccount checks id is a postable cash/bank account of the business in ctx.
func BankAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, field string) (sqlc.Account, error) {
	return checkAccount(ctx, q, id, field, "cash_bank")
}

func checkAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, field string, cats ...string) (sqlc.Account, error) {
	a, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: tenancy.From(ctx).ID, ID: id})
	if err != nil {
		return a, httpjson.Invalid(map[string]string{field: "not_found"})
	}
	if a.IsHeader || a.IsArchived {
		return a, httpjson.Invalid(map[string]string{field: "header_or_archived"})
	}
	if len(cats) > 0 {
		ok := false
		for _, c := range cats {
			ok = ok || a.Category == c
		}
		if !ok {
			return a, httpjson.Invalid(map[string]string{field: "wrong_account_category"})
		}
	}
	return a, nil
}

func checkContact(ctx context.Context, q dbx.Querier, id *uuid.UUID, field string) error {
	if id == nil {
		return nil
	}
	if _, err := contacts.Get(ctx, q, tenancy.From(ctx).ID, *id); err != nil {
		return httpjson.Invalid(map[string]string{field: "not_found"})
	}
	return nil
}

// TransferInput moves money between two cash/bank accounts.
type TransferInput struct {
	Date          datex.Date      `json:"date"`
	FromAccountID uuid.UUID       `json:"from_account_id"`
	ToAccountID   uuid.UUID       `json:"to_account_id"`
	Amount        decimal.Decimal `json:"amount"`
	Fee           decimal.Decimal `json:"fee"`
	FeeAccountID  *uuid.UUID      `json:"fee_account_id"` // default: bank_charges mapping
	Memo          string          `json:"memo"`
}

// SaveTransfer creates (id nil) or replaces a transfer and posts it.
func SaveTransfer(ctx context.Context, q dbx.Querier, id *uuid.UUID, in TransferInput) (sqlc.BankTransfer, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	var t sqlc.BankTransfer
	f := map[string]string{}
	if in.Date.IsZero() {
		f["date"] = "required"
	}
	in.Amount, in.Fee = money.Round2(in.Amount), money.Round2(in.Fee)
	if !in.Amount.IsPositive() {
		f["amount"] = "must_be_positive"
	}
	if in.Fee.IsNegative() {
		f["fee"] = "negative"
	}
	if in.FromAccountID == in.ToAccountID {
		f["to_account_id"] = "same_account"
	}
	if len(f) > 0 {
		return t, httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, in.Date.Time); err != nil {
		return t, err
	}
	if _, err := BankAccount(ctx, q, in.FromAccountID, "from_account_id"); err != nil {
		return t, err
	}
	if _, err := checkAccount(ctx, q, in.ToAccountID, "to_account_id", "cash_bank", "credit_card"); err != nil {
		return t, err
	}
	if in.Fee.IsPositive() {
		if in.FeeAccountID == nil {
			acct, err := ledger.Mapped(ctx, q, "bank_charges")
			if err != nil {
				return t, err
			}
			in.FeeAccountID = &acct
		} else if _, err := checkAccount(ctx, q, *in.FeeAccountID, "fee_account_id"); err != nil {
			return t, err
		}
	} else {
		in.FeeAccountID = nil
	}
	memo := strings.TrimSpace(in.Memo)
	var err error
	if id == nil {
		number, err := numbering.Next(ctx, q, b.ID, "bank_transfer", in.Date.Time)
		if err != nil {
			return t, err
		}
		t, err = qs.InsertBankTransfer(ctx, sqlc.InsertBankTransferParams{BusinessID: b.ID, Number: number, Date: in.Date.Time,
			FromAccountID: in.FromAccountID, ToAccountID: in.ToAccountID, Amount: in.Amount, Fee: in.Fee, FeeAccountID: in.FeeAccountID, Memo: memo})
		if err != nil {
			return t, err
		}
	} else {
		cur, err := qs.GetBankTransfer(ctx, sqlc.GetBankTransferParams{BusinessID: b.ID, ID: *id})
		if err != nil {
			return t, httpjson.ErrNotFound
		}
		if cur.VoidedAt != nil {
			return t, httpjson.Conflict("document_void", "this transfer is void")
		}
		if err := tenancy.CheckLockDate(ctx, cur.Date); err != nil {
			return t, err
		}
		if err := checkNotReconciled(ctx, q, SourceTransfer, cur.ID); err != nil {
			return t, err
		}
		if err := unlinkSource(ctx, q, SourceTransfer, cur.ID); err != nil {
			return t, err
		}
		t, err = qs.UpdateBankTransfer(ctx, sqlc.UpdateBankTransferParams{BusinessID: b.ID, ID: *id, Date: in.Date.Time,
			FromAccountID: in.FromAccountID, ToAccountID: in.ToAccountID, Amount: in.Amount, Fee: in.Fee, FeeAccountID: in.FeeAccountID, Memo: memo})
		if err != nil {
			return t, err
		}
	}
	lines := []ledger.Line{ledger.Dr(t.ToAccountID, t.Amount, t.Number), ledger.Cr(t.FromAccountID, t.Amount, t.Number)}
	if t.Fee.IsPositive() {
		lines = append(lines, ledger.Dr(*t.FeeAccountID, t.Fee, "Biaya transfer "+t.Number), ledger.Cr(t.FromAccountID, t.Fee, "Biaya transfer "+t.Number))
	}
	if _, err = ledger.Repost(ctx, q, ledger.Entry{Date: t.Date, SourceType: SourceTransfer, SourceID: &t.ID, SourceNumber: t.Number, Memo: memo, Lines: lines}); err != nil {
		return t, err
	}
	action := "create"
	if id != nil {
		action = "update"
	}
	return t, audit.Record(ctx, q, audit.Entry{Action: action, Entity: "bank_transfer", EntityID: t.ID,
		Summary: fmt.Sprintf("%s Rp%s", t.Number, t.Amount.StringFixed(0))})
}

// VoidTransfer reverses a transfer.
func VoidTransfer(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	t, err := qs.GetBankTransfer(ctx, sqlc.GetBankTransferParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if t.VoidedAt != nil {
		return httpjson.Conflict("document_void", "this transfer is already void")
	}
	if err := tenancy.CheckLockDate(ctx, t.Date); err != nil {
		return err
	}
	if err := checkNotReconciled(ctx, q, SourceTransfer, id); err != nil {
		return err
	}
	if err := unlinkSource(ctx, q, SourceTransfer, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, SourceTransfer, id); err != nil {
		return err
	}
	if err := qs.VoidBankTransfer(ctx, sqlc.VoidBankTransferParams{BusinessID: b.ID, ID: id}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "bank_transfer", EntityID: id, Summary: t.Number})
}

// TxLineInput is one counter-account line of a receive/spend transaction.
type TxLineInput struct {
	AccountID   uuid.UUID       `json:"account_id"`
	Description string          `json:"description"`
	Amount      decimal.Decimal `json:"amount"`
}

// TxInput is money received (kind receive) or spent (kind spend).
type TxInput struct {
	Kind      string        `json:"kind"`
	Date      datex.Date    `json:"date"`
	AccountID uuid.UUID     `json:"account_id"`
	ContactID *uuid.UUID    `json:"contact_id"`
	Memo      string        `json:"memo"`
	Lines     []TxLineInput `json:"lines"`
}

// TxView is a transaction with its lines.
type TxView struct {
	sqlc.BankTransaction
	Lines []sqlc.BankTransactionLine `json:"lines"`
}

func txSource(kind string) string {
	if kind == "receive" {
		return SourceReceive
	}
	return SourceSpend
}

// SaveTransaction creates (id nil) or replaces a receive/spend transaction.
func SaveTransaction(ctx context.Context, q dbx.Querier, id *uuid.UUID, in TxInput) (TxView, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	var v TxView
	f := map[string]string{}
	if in.Kind != "receive" && in.Kind != "spend" {
		f["kind"] = "invalid"
	}
	if in.Date.IsZero() {
		f["date"] = "required"
	}
	if len(in.Lines) == 0 {
		f["lines"] = "required"
	}
	total := money.Zero
	for i, l := range in.Lines {
		amt := money.Round2(l.Amount)
		if !amt.IsPositive() {
			f["lines."+strconv.Itoa(i)+".amount"] = "must_be_positive"
		}
		if l.AccountID == in.AccountID {
			f["lines."+strconv.Itoa(i)+".account_id"] = "same_as_bank_account"
		}
		total = total.Add(amt)
	}
	if len(f) > 0 {
		return v, httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, in.Date.Time); err != nil {
		return v, err
	}
	if _, err := checkAccount(ctx, q, in.AccountID, "account_id", "cash_bank", "credit_card"); err != nil {
		return v, err
	}
	if err := checkContact(ctx, q, in.ContactID, "contact_id"); err != nil {
		return v, err
	}
	for i, l := range in.Lines {
		if _, err := checkAccount(ctx, q, l.AccountID, "lines."+strconv.Itoa(i)+".account_id"); err != nil {
			return v, err
		}
	}
	memo := strings.TrimSpace(in.Memo)
	var t sqlc.BankTransaction
	var err error
	if id == nil {
		docType := "bank_receive"
		if in.Kind == "spend" {
			docType = "bank_spend"
		}
		number, err := numbering.Next(ctx, q, b.ID, docType, in.Date.Time)
		if err != nil {
			return v, err
		}
		t, err = qs.InsertBankTransaction(ctx, sqlc.InsertBankTransactionParams{BusinessID: b.ID, Kind: in.Kind, Number: number,
			Date: in.Date.Time, AccountID: in.AccountID, ContactID: in.ContactID, Memo: memo, Total: total})
		if err != nil {
			return v, err
		}
	} else {
		cur, err := qs.GetBankTransaction(ctx, sqlc.GetBankTransactionParams{BusinessID: b.ID, ID: *id})
		if err != nil {
			return v, httpjson.ErrNotFound
		}
		if cur.VoidedAt != nil {
			return v, httpjson.Conflict("document_void", "this transaction is void")
		}
		if cur.Kind != in.Kind {
			return v, httpjson.Invalid(map[string]string{"kind": "cannot_change"})
		}
		if err := tenancy.CheckLockDate(ctx, cur.Date); err != nil {
			return v, err
		}
		if err := checkNotReconciled(ctx, q, txSource(cur.Kind), cur.ID); err != nil {
			return v, err
		}
		if err := unlinkSource(ctx, q, txSource(cur.Kind), cur.ID); err != nil {
			return v, err
		}
		t, err = qs.UpdateBankTransaction(ctx, sqlc.UpdateBankTransactionParams{BusinessID: b.ID, ID: *id, Date: in.Date.Time,
			AccountID: in.AccountID, ContactID: in.ContactID, Memo: memo, Total: total})
		if err != nil {
			return v, err
		}
		if err := qs.DeleteBankTransactionLines(ctx, sqlc.DeleteBankTransactionLinesParams{BusinessID: b.ID, TransactionID: t.ID}); err != nil {
			return v, err
		}
	}
	entry := []ledger.Line{}
	for i, l := range in.Lines {
		amt := money.Round2(l.Amount)
		if _, err := qs.InsertBankTransactionLine(ctx, sqlc.InsertBankTransactionLineParams{BusinessID: b.ID, TransactionID: t.ID,
			LineNo: int32(i + 1), AccountID: l.AccountID, Description: strings.TrimSpace(l.Description), Amount: amt}); err != nil {
			return v, err
		}
		desc := l.Description
		if desc == "" {
			desc = memo
		}
		if in.Kind == "receive" {
			entry = append(entry, ledger.Cr(l.AccountID, amt, desc).WithContact(in.ContactID))
		} else {
			entry = append(entry, ledger.Dr(l.AccountID, amt, desc).WithContact(in.ContactID))
		}
	}
	if in.Kind == "receive" {
		entry = append(entry, ledger.Dr(t.AccountID, total, t.Number).WithContact(in.ContactID))
	} else {
		entry = append(entry, ledger.Cr(t.AccountID, total, t.Number).WithContact(in.ContactID))
	}
	if _, err = ledger.Repost(ctx, q, ledger.Entry{Date: t.Date, SourceType: txSource(t.Kind), SourceID: &t.ID, SourceNumber: t.Number, Memo: memo, Lines: entry}); err != nil {
		return v, err
	}
	action := "create"
	if id != nil {
		action = "update"
	}
	if err := audit.Record(ctx, q, audit.Entry{Action: action, Entity: "bank_" + t.Kind, EntityID: t.ID,
		Summary: fmt.Sprintf("%s Rp%s", t.Number, t.Total.StringFixed(0))}); err != nil {
		return v, err
	}
	return GetTransaction(ctx, q, t.ID)
}

// GetTransaction loads a receive/spend transaction.
func GetTransaction(ctx context.Context, q dbx.Querier, id uuid.UUID) (TxView, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	t, err := qs.GetBankTransaction(ctx, sqlc.GetBankTransactionParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return TxView{}, httpjson.ErrNotFound
	}
	lines, err := qs.ListBankTransactionLines(ctx, sqlc.ListBankTransactionLinesParams{BusinessID: b.ID, TransactionID: id})
	return TxView{BankTransaction: t, Lines: lines}, err
}

// VoidTransaction reverses a receive/spend transaction.
func VoidTransaction(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	t, err := qs.GetBankTransaction(ctx, sqlc.GetBankTransactionParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if t.VoidedAt != nil {
		return httpjson.Conflict("document_void", "this transaction is already void")
	}
	if err := tenancy.CheckLockDate(ctx, t.Date); err != nil {
		return err
	}
	src := txSource(t.Kind)
	if err := checkNotReconciled(ctx, q, src, id); err != nil {
		return err
	}
	if err := unlinkSource(ctx, q, src, id); err != nil {
		return err
	}
	if err := ledger.ReverseSource(ctx, q, src, id); err != nil {
		return err
	}
	if err := qs.VoidBankTransaction(ctx, sqlc.VoidBankTransactionParams{BusinessID: b.ID, ID: id}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "void", Entity: "bank_" + t.Kind, EntityID: id, Summary: t.Number})
}

// checkNotReconciled refuses changes to a document whose bank lines were
// cleared in a completed reconciliation.
func checkNotReconciled(ctx context.Context, q dbx.Querier, sourceType string, sourceID uuid.UUID) error {
	var n int
	err := q.QueryRow(ctx, `
		SELECT count(*) FROM bank_reconciliation_lines rl
		JOIN bank_reconciliations r ON r.id = rl.reconciliation_id AND r.status = 'completed'
		JOIN journal_lines l ON l.id = rl.journal_line_id
		JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.business_id = $1 AND e.source_type = $2 AND e.source_id = $3`, tenancy.From(ctx).ID, sourceType, sourceID).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return httpjson.Conflict("reconciled", "this transaction is in a completed bank reconciliation; undo the reconciliation first")
	}
	return nil
}

// unlinkSource removes statement links to the lines of a document that is
// being voided and sets those statement lines back to unmatched.
func unlinkSource(ctx context.Context, q dbx.Querier, sourceType string, sourceID uuid.UUID) error {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `
		DELETE FROM bank_statement_matches m USING journal_lines l, journal_entries e
		WHERE m.business_id = $1 AND l.id = m.journal_line_id AND e.id = l.entry_id AND e.source_type = $2 AND e.source_id = $3
		RETURNING m.statement_line_id`, b.ID, sourceType, sourceID)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = q.Exec(ctx, `
		UPDATE bank_statement_lines s SET status = 'unmatched', created_source_type = '', created_source_id = NULL, updated_at = now()
		WHERE s.business_id = $1 AND s.id = ANY($2)
		  AND NOT EXISTS (SELECT 1 FROM bank_statement_matches m WHERE m.statement_line_id = s.id)`, b.ID, ids)
	return err
}

// GiroInput registers a cheque or bilyet giro received.
type GiroInput struct {
	GiroNumber       string          `json:"giro_number"`
	BankName         string          `json:"bank_name"`
	ContactID        *uuid.UUID      `json:"contact_id"`
	Amount           decimal.Decimal `json:"amount"`
	ReceivedDate     datex.Date      `json:"received_date"`
	DueDate          datex.Date      `json:"due_date"`
	CounterAccountID *uuid.UUID      `json:"counter_account_id"` // default: AR
	Memo             string          `json:"memo"`
}

// ReceiveGiro registers a giro: Dr giro receivable / Cr counter (AR, with contact).
func ReceiveGiro(ctx context.Context, q dbx.Querier, in GiroInput) (sqlc.GiroReceivable, error) {
	b := tenancy.From(ctx)
	var g sqlc.GiroReceivable
	f := map[string]string{}
	if strings.TrimSpace(in.GiroNumber) == "" {
		f["giro_number"] = "required"
	}
	in.Amount = money.Round2(in.Amount)
	if !in.Amount.IsPositive() {
		f["amount"] = "must_be_positive"
	}
	if in.ReceivedDate.IsZero() {
		f["received_date"] = "required"
	}
	if in.DueDate.IsZero() {
		in.DueDate = in.ReceivedDate
	} else if in.DueDate.Before(in.ReceivedDate.Time) {
		f["due_date"] = "before_received_date"
	}
	if len(f) > 0 {
		return g, httpjson.Invalid(f)
	}
	if err := tenancy.CheckLockDate(ctx, in.ReceivedDate.Time); err != nil {
		return g, err
	}
	if err := checkContact(ctx, q, in.ContactID, "contact_id"); err != nil {
		return g, err
	}
	if in.CounterAccountID == nil {
		ar, err := ledger.Mapped(ctx, q, "ar")
		if err != nil {
			return g, err
		}
		in.CounterAccountID = &ar
	} else if _, err := checkAccount(ctx, q, *in.CounterAccountID, "counter_account_id"); err != nil {
		return g, err
	}
	giroAcct, err := ledger.Mapped(ctx, q, "giro_receivable")
	if err != nil {
		return g, err
	}
	g, err = sqlc.New(q).InsertGiro(ctx, sqlc.InsertGiroParams{BusinessID: b.ID, GiroNumber: strings.TrimSpace(in.GiroNumber),
		BankName: strings.TrimSpace(in.BankName), ContactID: in.ContactID, Amount: in.Amount, ReceivedDate: in.ReceivedDate.Time,
		DueDate: in.DueDate.Time, CounterAccountID: *in.CounterAccountID, Memo: strings.TrimSpace(in.Memo)})
	if err != nil {
		return g, err
	}
	desc := "Giro " + g.GiroNumber
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: g.ReceivedDate, SourceType: SourceGiro, SourceID: &g.ID, SourceNumber: g.GiroNumber,
		Memo: desc, Lines: []ledger.Line{ledger.Dr(giroAcct, g.Amount, desc).WithContact(g.ContactID), ledger.Cr(g.CounterAccountID, g.Amount, desc).WithContact(g.ContactID)}}); err != nil {
		return g, err
	}
	return g, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "giro", EntityID: g.ID, Summary: fmt.Sprintf("%s Rp%s", desc, g.Amount.StringFixed(0))})
}

// ClearGiro deposits a held giro: Dr bank / Cr giro receivable.
func ClearGiro(ctx context.Context, q dbx.Querier, id uuid.UUID, date time.Time, bankAccountID uuid.UUID) (sqlc.GiroReceivable, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	g, err := qs.GetGiroForUpdate(ctx, sqlc.GetGiroForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return g, httpjson.ErrNotFound
	}
	if g.Status != "held" {
		return g, httpjson.Conflict("giro_not_held", "only a held giro can be cleared")
	}
	if date.IsZero() {
		return g, httpjson.Invalid(map[string]string{"date": "required"})
	}
	if date.Before(g.ReceivedDate) {
		return g, httpjson.Invalid(map[string]string{"date": "before_received_date"})
	}
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return g, err
	}
	if _, err := BankAccount(ctx, q, bankAccountID, "account_id"); err != nil {
		return g, err
	}
	giroAcct, err := ledger.Mapped(ctx, q, "giro_receivable")
	if err != nil {
		return g, err
	}
	desc := "Pencairan giro " + g.GiroNumber
	if _, err := ledger.Post(ctx, q, ledger.Entry{Date: date, SourceType: SourceGiroClearing, SourceID: &g.ID, SourceNumber: g.GiroNumber, Memo: desc,
		Lines: []ledger.Line{ledger.Dr(bankAccountID, g.Amount, desc).WithContact(g.ContactID), ledger.Cr(giroAcct, g.Amount, desc).WithContact(g.ContactID)}}); err != nil {
		return g, err
	}
	g, err = qs.SetGiroStatus(ctx, sqlc.SetGiroStatusParams{BusinessID: b.ID, ID: id, Status: "cleared", DepositAccountID: &bankAccountID, ClearedDate: &date})
	if err != nil {
		return g, err
	}
	return g, audit.Record(ctx, q, audit.Entry{Action: "post", Entity: "giro", EntityID: g.ID, Summary: desc})
}

// BounceGiro marks a held giro as bounced (tolak) or voids it: the receipt
// is reversed, so the customer owes the amount again.
func BounceGiro(ctx context.Context, q dbx.Querier, id uuid.UUID, status string) (sqlc.GiroReceivable, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	g, err := qs.GetGiroForUpdate(ctx, sqlc.GetGiroForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return g, httpjson.ErrNotFound
	}
	if g.Status != "held" {
		return g, httpjson.Conflict("giro_not_held", "only a held giro can be bounced or voided")
	}
	if err := tenancy.CheckLockDate(ctx, g.ReceivedDate); err != nil {
		return g, err
	}
	if err := ledger.ReverseSource(ctx, q, SourceGiro, id); err != nil {
		return g, err
	}
	g, err = qs.SetGiroStatus(ctx, sqlc.SetGiroStatusParams{BusinessID: b.ID, ID: id, Status: status})
	if err != nil {
		return g, err
	}
	action := "void"
	if status == "bounced" {
		action = "update"
	}
	return g, audit.Record(ctx, q, audit.Entry{Action: action, Entity: "giro", EntityID: g.ID, Summary: "Giro " + g.GiroNumber + " " + status})
}

// UnclearGiro undoes a clearing: the giro is held again.
func UnclearGiro(ctx context.Context, q dbx.Querier, id uuid.UUID) (sqlc.GiroReceivable, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	g, err := qs.GetGiroForUpdate(ctx, sqlc.GetGiroForUpdateParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return g, httpjson.ErrNotFound
	}
	if g.Status != "cleared" || g.ClearedDate == nil {
		return g, httpjson.Conflict("giro_not_cleared", "this giro is not cleared")
	}
	if err := tenancy.CheckLockDate(ctx, *g.ClearedDate); err != nil {
		return g, err
	}
	if err := checkNotReconciled(ctx, q, SourceGiroClearing, id); err != nil {
		return g, err
	}
	if err := unlinkSource(ctx, q, SourceGiroClearing, id); err != nil {
		return g, err
	}
	if err := ledger.ReverseSource(ctx, q, SourceGiroClearing, id); err != nil {
		return g, err
	}
	g, err = qs.SetGiroStatus(ctx, sqlc.SetGiroStatusParams{BusinessID: b.ID, ID: id, Status: "held"})
	if err != nil {
		return g, err
	}
	return g, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "giro", EntityID: g.ID, Summary: "Giro " + g.GiroNumber + " dibatalkan pencairannya"})
}
