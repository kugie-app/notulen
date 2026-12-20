package banking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/banking/statement"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/export"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxStatementBytes caps a statement upload.
const MaxStatementBytes = 10 << 20

func init() {
	app.Register(app.Module{Name: "banking", Mount: Mount})
	app.SyncTable("bank_statement_lines", "bank_transfers", "bank_transactions")
	shapes.TableModule["bank_statement_lines"] = tenancy.ModBank
	shapes.TableModule["bank_transfers"] = tenancy.ModBank
	shapes.TableModule["bank_transactions"] = tenancy.ModBank
	app.RegisterActionSource("bank_unmatched", unmatchedSource)
	app.RegisterActionSource("giro_due", giroDueSource)
}

type handlers struct{ d *app.Deps }

// Mount adds the cash and bank endpoints.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModBank, tenancy.View)
	create := tenancy.Require(tenancy.ModBank, tenancy.Create)
	edit := tenancy.Require(tenancy.ModBank, tenancy.Edit)
	del := tenancy.Require(tenancy.ModBank, tenancy.Delete)

	r.With(view).Method("GET", "/bank-accounts", httpjson.Handler(h.listAccounts))
	r.With(view).Method("GET", "/bank-accounts/{id}/statement-report", httpjson.Handler(h.statementReport))
	r.With(view).Method("GET", "/bank-accounts/{id}/statement-lines", httpjson.Handler(h.listLines))
	r.With(view).Method("GET", "/bank-accounts/{id}/book-lines", httpjson.Handler(h.bookLines))
	r.With(create).Method("POST", "/bank-accounts/{id}/statement-imports", httpjson.Handler(h.importStatement))
	r.With(view).Method("GET", "/statement-formats", httpjson.Handler(h.formats))

	r.With(view).Method("GET", "/bank-statement-lines/{id}/suggestions", httpjson.Handler(h.suggestions))
	r.With(edit).Method("POST", "/bank-statement-lines/match", httpjson.Handler(h.match))
	r.With(edit).Method("POST", "/bank-statement-lines/{id}/unmatch", httpjson.Handler(h.unmatch))
	r.With(edit).Method("POST", "/bank-statement-lines/{id}/ignore", httpjson.Handler(h.ignore(true)))
	r.With(edit).Method("POST", "/bank-statement-lines/{id}/unignore", httpjson.Handler(h.ignore(false)))
	r.With(create).Method("POST", "/bank-statement-lines/{id}/create", httpjson.Handler(h.createFromLine))

	r.With(view).Method("GET", "/bank-rules", httpjson.Handler(h.listRules))
	r.With(create).Method("POST", "/bank-rules", httpjson.Handler(h.createRule))
	r.With(edit).Method("PUT", "/bank-rules/{id}", httpjson.Handler(h.updateRule))
	r.With(del).Method("DELETE", "/bank-rules/{id}", httpjson.Handler(h.deleteRule))

	r.With(view).Method("GET", "/bank-transfers", httpjson.Handler(h.listTransfers))
	r.With(create).Method("POST", "/bank-transfers", httpjson.Handler(h.createTransfer))
	r.With(view).Method("GET", "/bank-transfers/{id}", httpjson.Handler(h.getTransfer))
	r.With(edit).Method("PUT", "/bank-transfers/{id}", httpjson.Handler(h.updateTransfer))
	r.With(del).Method("POST", "/bank-transfers/{id}/void", httpjson.Handler(h.voidTransfer))

	r.With(view).Method("GET", "/bank-transactions", httpjson.Handler(h.listTransactions))
	r.With(create).Method("POST", "/bank-transactions", httpjson.Handler(h.createTransaction))
	r.With(view).Method("GET", "/bank-transactions/{id}", httpjson.Handler(h.getTransaction))
	r.With(edit).Method("PUT", "/bank-transactions/{id}", httpjson.Handler(h.updateTransaction))
	r.With(del).Method("POST", "/bank-transactions/{id}/void", httpjson.Handler(h.voidTransaction))

	r.With(view).Method("GET", "/giros", httpjson.Handler(h.listGiros))
	r.With(create).Method("POST", "/giros", httpjson.Handler(h.receiveGiro))
	r.With(edit).Method("POST", "/giros/{id}/clear", httpjson.Handler(h.clearGiro))
	r.With(edit).Method("POST", "/giros/{id}/unclear", httpjson.Handler(h.giroAction(func(r *http.Request, tx pgx.Tx, id uuid.UUID) (sqlc.GiroReceivable, error) {
		return UnclearGiro(r.Context(), tx, id)
	})))
	r.With(edit).Method("POST", "/giros/{id}/bounce", httpjson.Handler(h.giroAction(func(r *http.Request, tx pgx.Tx, id uuid.UUID) (sqlc.GiroReceivable, error) {
		return BounceGiro(r.Context(), tx, id, "bounced")
	})))
	r.With(del).Method("POST", "/giros/{id}/void", httpjson.Handler(h.giroAction(func(r *http.Request, tx pgx.Tx, id uuid.UUID) (sqlc.GiroReceivable, error) {
		return BounceGiro(r.Context(), tx, id, "void")
	})))

	r.With(view).Method("GET", "/bank-reconciliations", httpjson.Handler(h.listReconciliations))
	r.With(edit).Method("POST", "/bank-reconciliations", httpjson.Handler(h.startReconciliation))
	r.With(view).Method("GET", "/bank-reconciliations/{id}", httpjson.Handler(h.getReconciliation))
	r.With(view).Method("GET", "/bank-reconciliations/{id}/report", httpjson.Handler(h.reconciliationReport))
	r.With(edit).Method("PATCH", "/bank-reconciliations/{id}", httpjson.Handler(h.updateReconciliation))
	r.With(edit).Method("POST", "/bank-reconciliations/{id}/complete", httpjson.Handler(h.completeReconciliation))
	r.With(edit).Method("DELETE", "/bank-reconciliations/{id}", httpjson.Handler(h.undoReconciliation))
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, httpjson.ErrNotFound
	}
	return id, nil
}

func dateParam(r *http.Request, key string) (*time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(datex.Layout, v)
	if err != nil {
		return nil, httpjson.Invalid(map[string]string{key: "invalid_date"})
	}
	return &t, nil
}

func (h *handlers) tx(r *http.Request, fn func(tx pgx.Tx) error) error {
	return dbx.WithTx(r.Context(), h.d.Pool, fn)
}

// AccountSummary is a cash/bank account on the "Kas dan bank" screen.
type AccountSummary struct {
	ID                uuid.UUID        `json:"id"`
	Code              string           `json:"code"`
	Name              string           `json:"name"`
	BankName          string           `json:"bank_name"`
	BankAccountNumber string           `json:"bank_account_number"`
	BookBalance       decimal.Decimal  `json:"book_balance"`
	StatementBalance  *decimal.Decimal `json:"statement_balance"`
	StatementDate     *time.Time       `json:"statement_date"`
	Unmatched         int              `json:"unmatched"`
	ReconciledThrough *time.Time       `json:"reconciled_through"`
}

func (h *handlers) listAccounts(w http.ResponseWriter, r *http.Request) error {
	b := tenancy.From(r.Context())
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT a.id, a.code, a.name, a.bank_name, a.bank_account_number,
		  COALESCE((SELECT sum(l.debit - l.credit) FROM journal_lines l WHERE l.business_id = a.business_id AND l.account_id = a.id), 0),
		  (SELECT s.balance FROM bank_statement_lines s WHERE s.business_id = a.business_id AND s.account_id = a.id AND s.balance IS NOT NULL
		     ORDER BY s.date DESC, s.created_at DESC LIMIT 1),
		  (SELECT max(s.date) FROM bank_statement_lines s WHERE s.business_id = a.business_id AND s.account_id = a.id),
		  (SELECT count(*) FROM bank_statement_lines s WHERE s.business_id = a.business_id AND s.account_id = a.id AND s.status = 'unmatched'),
		  (SELECT max(statement_end_date) FROM bank_reconciliations c WHERE c.business_id = a.business_id AND c.account_id = a.id AND c.status = 'completed')
		FROM accounts a
		WHERE a.business_id = $1 AND a.category = 'cash_bank' AND NOT a.is_header AND NOT a.is_archived
		ORDER BY a.code`, b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []AccountSummary{}
	for rows.Next() {
		var s AccountSummary
		var sb decimal.NullDecimal
		if err := rows.Scan(&s.ID, &s.Code, &s.Name, &s.BankName, &s.BankAccountNumber, &s.BookBalance, &sb, &s.StatementDate, &s.Unmatched, &s.ReconciledThrough); err != nil {
			return err
		}
		if sb.Valid {
			s.StatementBalance = &sb.Decimal
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func monthRange(r *http.Request) (time.Time, time.Time, error) {
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, -1)
	if f, err := dateParam(r, "from"); err != nil {
		return from, to, err
	} else if f != nil {
		from = *f
	}
	if t, err := dateParam(r, "to"); err != nil {
		return from, to, err
	} else if t != nil {
		to = *t
	}
	return from, to, nil
}

func (h *handlers) statementReport(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	from, to, err := monthRange(r)
	if err != nil {
		return err
	}
	rep, err := AccountStatement(r.Context(), h.d.Pool, id, from, to, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

func (h *handlers) listLines(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	f := LineFilter{AccountID: id, Status: r.URL.Query().Get("status"), Desc: r.URL.Query().Get("order") == "desc"}
	if f.From, err = dateParam(r, "from"); err != nil {
		return err
	}
	if f.To, err = dateParam(r, "to"); err != nil {
		return err
	}
	f.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	f.Offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if _, err := BankAccount(r.Context(), h.d.Pool, id, "id"); err != nil {
		return httpjson.ErrNotFound
	}
	out, err := ListLines(r.Context(), h.d.Pool, f)
	if err != nil {
		return err
	}
	if p := r.URL.Query().Get("paged"); p == "1" || p == "true" {
		total, err := CountLines(r.Context(), h.d.Pool, f)
		if err != nil {
			return err
		}
		httpjson.OK(w, LinePage{Items: out, Total: total, Limit: effectiveLimit(f.Limit), Offset: max(f.Offset, 0)})
		return nil
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) bookLines(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	from, err := dateParam(r, "from")
	if err != nil {
		return err
	}
	to, err := dateParam(r, "to")
	if err != nil {
		return err
	}
	out, err := UnmatchedBookLines(r.Context(), h.d.Pool, id, from, to)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) formats(w http.ResponseWriter, r *http.Request) error {
	httpjson.OK(w, StatementFormats())
	return nil
}

func (h *handlers) importStatement(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxStatementBytes+1<<20)
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return httpjson.BadRequest("bad_upload", "send the statement as multipart field 'file' (max 10 MB)")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxStatementBytes+1))
	if err != nil {
		return httpjson.BadRequest("bad_upload", "could not read the file")
	}
	if len(data) > MaxStatementBytes {
		return httpjson.BadRequest("file_too_large", "statement files are limited to 10 MB")
	}
	in := ImportInput{AccountID: id, FileName: path.Base(hdr.Filename), Data: data, Format: r.FormValue("format")}
	if m := r.FormValue("mapping"); m != "" {
		var mp statement.Mapping
		if err := json.Unmarshal([]byte(m), &mp); err != nil {
			return httpjson.Invalid(map[string]string{"mapping": "invalid_json"})
		}
		in.Mapping = &mp
		if in.Format == "" {
			in.Format = "custom"
		}
	}
	if y, err := strconv.Atoi(r.FormValue("year")); err == nil {
		in.Year = y
	}
	if dry := r.URL.Query().Get("dry_run"); dry == "1" || dry == "true" {
		prev, err := PreviewImport(r.Context(), h.d.Pool, in)
		if err != nil {
			return err
		}
		httpjson.OK(w, prev)
		return nil
	}
	res, err := ImportStatement(r.Context(), h.d, in, hdr.Header.Get("Content-Type"))
	if err != nil {
		return err
	}
	httpjson.Created(w, res)
	return nil
}

// ImportStatement imports a statement file into a bank account for the
// business in ctx, as POST /bank-accounts/{id}/statement-imports does: the
// original file is kept as an attachment in object storage when storage is
// configured and the plan's quota allows, then the lines are stored in one
// transaction (audited by Import). contentType is the file's MIME type.
func ImportStatement(ctx context.Context, d *app.Deps, in ImportInput, contentType string) (ImportResult, error) {
	b := tenancy.From(ctx)
	ct := contentTypeOr(contentType)
	var key string
	if d.Files != nil {
		biz, err := sqlc.New(d.Pool).GetBusiness(ctx, b.ID)
		if err != nil {
			return ImportResult{}, err
		}
		if biz.StorageUsedBytes+int64(len(in.Data)) <= plans.For(d.Cfg, b).StorageBytes {
			key = fmt.Sprintf("b/%s/%s/%s", b.ID, uuid.NewString(), safeName(in.FileName))
			if _, err := d.Files.Put(ctx, key, bytes.NewReader(in.Data), int64(len(in.Data)), ct); err != nil {
				return ImportResult{}, err
			}
		}
	}
	var res ImportResult
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		if key != "" {
			q := sqlc.New(tx)
			att, err := q.CreateAttachment(ctx, sqlc.CreateAttachmentParams{BusinessID: b.ID, ObjectKey: key, FileName: in.FileName,
				ContentType: ct, SizeBytes: int64(len(in.Data)), Entity: "bank_statement_import", EntityID: &in.AccountID, UploadedBy: &b.UserID})
			if err != nil {
				return err
			}
			if _, err := q.AddStorageUsed(ctx, sqlc.AddStorageUsedParams{ID: b.ID, StorageUsedBytes: int64(len(in.Data))}); err != nil {
				return err
			}
			in.AttachmentID = &att.ID
		}
		var err error
		res, err = Import(ctx, tx, in)
		return err
	})
	if err != nil {
		if key != "" {
			_ = d.Files.Delete(ctx, key)
		}
		return res, err
	}
	return res, nil
}

func safeName(n string) string {
	var sb strings.Builder
	for _, c := range n {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '_':
			sb.WriteRune(c)
		default:
			sb.WriteByte('_')
		}
	}
	if sb.Len() == 0 {
		return "statement"
	}
	return sb.String()
}

func (h *handlers) suggestions(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	out, err := Suggest(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) match(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		StatementLineIDs []uuid.UUID `json:"statement_line_ids"`
		JournalLineIDs   []uuid.UUID `json:"journal_line_ids"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return Match(r.Context(), tx, in.StatementLineIDs, in.JournalLineIDs) }); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"matched": len(in.StatementLineIDs)})
	return nil
}

func (h *handlers) unmatch(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return Unmatch(r.Context(), tx, id) }); err != nil {
		return err
	}
	l, err := sqlc.New(h.d.Pool).GetStatementLine(r.Context(), sqlc.GetStatementLineParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		return err
	}
	httpjson.OK(w, l)
	return nil
}

func (h *handlers) ignore(ignored bool) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		var l sqlc.BankStatementLine
		if err := h.tx(r, func(tx pgx.Tx) (err error) { l, err = SetIgnored(r.Context(), tx, id, ignored); return err }); err != nil {
			return err
		}
		httpjson.OK(w, l)
		return nil
	}
}

func (h *handlers) createFromLine(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in CreateInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var v LineView
	if err := h.tx(r, func(tx pgx.Tx) (err error) { v, err = CreateFromLine(r.Context(), tx, id, in); return err }); err != nil {
		return err
	}
	httpjson.Created(w, v)
	return nil
}

func (h *handlers) listRules(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListBankRules(r.Context(), tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	out, err := ruleRows(r.Context(), h.d.Pool, rows)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) saveRule(w http.ResponseWriter, r *http.Request, id *uuid.UUID) error {
	var in RuleInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var out sqlc.BankRule
	if err := h.tx(r, func(tx pgx.Tx) (err error) { out, err = SaveRule(r.Context(), tx, id, in); return err }); err != nil {
		return err
	}
	if id == nil {
		httpjson.Created(w, out)
	} else {
		httpjson.OK(w, out)
	}
	return nil
}

func (h *handlers) createRule(w http.ResponseWriter, r *http.Request) error {
	return h.saveRule(w, r, nil)
}

func (h *handlers) updateRule(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.saveRule(w, r, &id)
}

func (h *handlers) deleteRule(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	err = h.tx(r, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).DeleteBankRule(r.Context(), sqlc.DeleteBankRuleParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		return auditDelete(r, tx, "bank_rule", id)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// TransferRow is a transfer in a list.
type TransferRow struct {
	sqlc.BankTransfer
	FromAccount string `json:"from_account"`
	ToAccount   string `json:"to_account"`
}

func (h *handlers) listTransfers(w http.ResponseWriter, r *http.Request) error {
	from, to, err := monthRange(r)
	if err != nil {
		return err
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT t.id, t.business_id, t.number, t.date, t.from_account_id, t.to_account_id, t.amount, t.fee, t.fee_account_id, t.memo,
		       t.voided_at, t.created_at, t.updated_at, fa.code || ' ' || fa.name, ta.code || ' ' || ta.name
		FROM bank_transfers t JOIN accounts fa ON fa.id = t.from_account_id JOIN accounts ta ON ta.id = t.to_account_id
		WHERE t.business_id = $1 AND t.date BETWEEN $2 AND $3 ORDER BY t.date DESC, t.number DESC`, tenancy.From(r.Context()).ID, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []TransferRow{}
	for rows.Next() {
		var t TransferRow
		if err := rows.Scan(&t.ID, &t.BusinessID, &t.Number, &t.Date, &t.FromAccountID, &t.ToAccountID, &t.Amount, &t.Fee, &t.FeeAccountID,
			&t.Memo, &t.VoidedAt, &t.CreatedAt, &t.UpdatedAt, &t.FromAccount, &t.ToAccount); err != nil {
			return err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) saveTransfer(w http.ResponseWriter, r *http.Request, id *uuid.UUID) error {
	var in TransferInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var t sqlc.BankTransfer
	if err := h.tx(r, func(tx pgx.Tx) (err error) { t, err = SaveTransfer(r.Context(), tx, id, in); return err }); err != nil {
		return err
	}
	if id == nil {
		httpjson.Created(w, t)
	} else {
		httpjson.OK(w, t)
	}
	return nil
}

func (h *handlers) createTransfer(w http.ResponseWriter, r *http.Request) error {
	return h.saveTransfer(w, r, nil)
}

func (h *handlers) updateTransfer(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.saveTransfer(w, r, &id)
}

func (h *handlers) getTransfer(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	t, err := sqlc.New(h.d.Pool).GetBankTransfer(r.Context(), sqlc.GetBankTransferParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	httpjson.OK(w, t)
	return nil
}

func (h *handlers) voidTransfer(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidTransfer(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.getTransfer(w, r)
}

func (h *handlers) listTransactions(w http.ResponseWriter, r *http.Request) error {
	from, to, err := monthRange(r)
	if err != nil {
		return err
	}
	var kind, acct *string
	if v := r.URL.Query().Get("kind"); v != "" {
		kind = &v
	}
	if v := r.URL.Query().Get("account_id"); v != "" {
		acct = &v
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT id, business_id, kind, number, date, account_id, contact_id, memo, total, voided_at, created_at, updated_at
		FROM bank_transactions
		WHERE business_id = $1 AND date BETWEEN $2 AND $3 AND ($4::text IS NULL OR kind = $4) AND ($5::uuid IS NULL OR account_id = $5)
		ORDER BY date DESC, number DESC`, tenancy.From(r.Context()).ID, from, to, kind, acct)
	if err != nil {
		return err
	}
	txs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sqlc.BankTransaction])
	if err != nil {
		return err
	}
	out, err := transactionRows(r.Context(), h.d.Pool, txs)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) saveTransaction(w http.ResponseWriter, r *http.Request, id *uuid.UUID) error {
	var in TxInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var v TxView
	if err := h.tx(r, func(tx pgx.Tx) (err error) { v, err = SaveTransaction(r.Context(), tx, id, in); return err }); err != nil {
		return err
	}
	if id == nil {
		httpjson.Created(w, v)
	} else {
		httpjson.OK(w, v)
	}
	return nil
}

func (h *handlers) createTransaction(w http.ResponseWriter, r *http.Request) error {
	return h.saveTransaction(w, r, nil)
}

func (h *handlers) updateTransaction(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	return h.saveTransaction(w, r, &id)
}

func (h *handlers) getTransaction(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	v, err := GetTransaction(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, v)
	return nil
}

func (h *handlers) voidTransaction(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return VoidTransaction(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.getTransaction(w, r)
}

func (h *handlers) listGiros(w http.ResponseWriter, r *http.Request) error {
	var status *string
	if v := r.URL.Query().Get("status"); v != "" {
		status = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListGiros(r.Context(), sqlc.ListGirosParams{BusinessID: tenancy.From(r.Context()).ID, Status: status})
	if err != nil {
		return err
	}
	out, err := giroRows(r.Context(), h.d.Pool, rows)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) receiveGiro(w http.ResponseWriter, r *http.Request) error {
	var in GiroInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var g sqlc.GiroReceivable
	if err := h.tx(r, func(tx pgx.Tx) (err error) { g, err = ReceiveGiro(r.Context(), tx, in); return err }); err != nil {
		return err
	}
	httpjson.Created(w, g)
	return nil
}

func (h *handlers) clearGiro(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in struct {
		Date      datex.Date `json:"date"`
		AccountID uuid.UUID  `json:"account_id"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var g sqlc.GiroReceivable
	if err := h.tx(r, func(tx pgx.Tx) (err error) {
		g, err = ClearGiro(r.Context(), tx, id, in.Date.Time, in.AccountID)
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, g)
	return nil
}

func (h *handlers) giroAction(fn func(r *http.Request, tx pgx.Tx, id uuid.UUID) (sqlc.GiroReceivable, error)) httpjson.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r)
		if err != nil {
			return err
		}
		var g sqlc.GiroReceivable
		if err := h.tx(r, func(tx pgx.Tx) (err error) { g, err = fn(r, tx, id); return err }); err != nil {
			return err
		}
		httpjson.OK(w, g)
		return nil
	}
}

func (h *handlers) listReconciliations(w http.ResponseWriter, r *http.Request) error {
	p := sqlc.ListReconciliationsParams{BusinessID: tenancy.From(r.Context()).ID}
	if v, err := uuid.Parse(r.URL.Query().Get("account_id")); err == nil {
		p.AccountID = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListReconciliations(r.Context(), p)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) startReconciliation(w http.ResponseWriter, r *http.Request) error {
	var in ReconcileInput
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var v ReconcileView
	if err := h.tx(r, func(tx pgx.Tx) (err error) { v, err = StartReconciliation(r.Context(), tx, in); return err }); err != nil {
		return err
	}
	httpjson.Created(w, v)
	return nil
}

func (h *handlers) getReconciliation(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	v, err := GetReconciliation(r.Context(), h.d.Pool, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, v)
	return nil
}

func (h *handlers) reconciliationReport(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	rep, err := ReconciliationReport(r.Context(), h.d.Pool, id, r.URL.Query().Get("lang"))
	if err != nil {
		return err
	}
	return export.Respond(w, r, rep)
}

func (h *handlers) updateReconciliation(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in struct {
		Add                 []uuid.UUID      `json:"add"`
		Remove              []uuid.UUID      `json:"remove"`
		StatementEndBalance *decimal.Decimal `json:"statement_end_balance"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	var v ReconcileView
	if err := h.tx(r, func(tx pgx.Tx) (err error) {
		v, err = UpdateReconciliation(r.Context(), tx, id, in.Add, in.Remove, in.StatementEndBalance)
		return err
	}); err != nil {
		return err
	}
	httpjson.OK(w, v)
	return nil
}

func (h *handlers) completeReconciliation(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var v ReconcileView
	if err := h.tx(r, func(tx pgx.Tx) (err error) { v, err = CompleteReconciliation(r.Context(), tx, id); return err }); err != nil {
		return err
	}
	httpjson.OK(w, v)
	return nil
}

func (h *handlers) undoReconciliation(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.tx(r, func(tx pgx.Tx) error { return UndoReconciliation(r.Context(), tx, id) }); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func contentTypeOr(ct string) string {
	if ct == "" {
		return "application/octet-stream"
	}
	return ct
}

func auditDelete(r *http.Request, tx pgx.Tx, entity string, id uuid.UUID) error {
	return audit.Record(r.Context(), tx, audit.Entry{Action: "delete", Entity: entity, EntityID: id})
}
