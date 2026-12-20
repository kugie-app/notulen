package ledger

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.OnBusinessCreated("chart_of_accounts", SeedChart)
	app.Register(app.Module{Name: "ledger", Mount: Mount})
}

type handlers struct{ d *app.Deps }

// Mount adds /accounts, /account-mappings, /journals, /opening-balances and /year-close.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModLedger, tenancy.View)
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.View)).Method("GET", "/accounts", httpjson.Handler(h.listAccounts))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Create)).Method("POST", "/accounts", httpjson.Handler(h.createAccount))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("PATCH", "/accounts/{id}", httpjson.Handler(h.updateAccount))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Delete)).Method("DELETE", "/accounts/{id}", httpjson.Handler(h.deleteAccount))
	r.With(view).Method("GET", "/accounts/{id}/ledger", httpjson.Handler(h.accountLedger))

	r.With(view).Method("GET", "/account-mappings", httpjson.Handler(h.listMappings))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("PUT", "/account-mappings/{key}", httpjson.Handler(h.setMapping))

	r.With(view).Method("GET", "/journals", httpjson.Handler(h.listJournals))
	r.With(view).Method("GET", "/journals/{id}", httpjson.Handler(h.getJournal))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Create)).Method("POST", "/journals", httpjson.Handler(h.createJournal))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("POST", "/journals/{id}/reverse", httpjson.Handler(h.reverseJournal))

	r.With(view).Method("GET", "/opening-balances", httpjson.Handler(h.getOpening))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("PUT", "/opening-balances", httpjson.Handler(h.setOpening))

	r.With(view).Method("GET", "/year-close", httpjson.Handler(h.listYearCloses))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("POST", "/year-close", httpjson.Handler(h.closeYear))
}

// AccountView is an account with its balance in its normal direction.
type AccountView struct {
	sqlc.Account
	Balance     decimal.Decimal `json:"balance"`
	NormalDebit bool            `json:"normal_debit"`
	TypeCode    string          `json:"type_code"`
}

func (h *handlers) listAccounts(w http.ResponseWriter, r *http.Request) error {
	b := tenancy.From(r.Context())
	accts, err := sqlc.New(h.d.Pool).ListAccounts(r.Context(), b.ID)
	if err != nil {
		return err
	}
	asOf := time.Now()
	if v, err := time.Parse("2006-01-02", r.URL.Query().Get("as_of")); err == nil {
		asOf = v
	}
	bal, err := Balances(r.Context(), h.d.Pool, b.ID, nil, asOf)
	if err != nil {
		return err
	}
	out := make([]AccountView, 0, len(accts))
	for _, a := range accts {
		v := bal[a.ID]
		nd := NormalDebit(a.Category)
		if !nd {
			v = v.Neg()
		}
		out = append(out, AccountView{Account: a, Balance: v, NormalDebit: nd, TypeCode: TypeCode[a.Category]})
	}
	httpjson.OK(w, out)
	return nil
}

// Balances returns debit-minus-credit per account for entries dated in
// [from, to]. from nil means from the beginning.
func Balances(ctx context.Context, q dbx.Querier, businessID uuid.UUID, from *time.Time, to time.Time) (map[uuid.UUID]decimal.Decimal, error) {
	rows, err := q.Query(ctx, `
		SELECT l.account_id, sum(l.debit - l.credit)
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND e.date <= $2 AND ($3::date IS NULL OR e.date >= $3)
		GROUP BY l.account_id`, businessID, to, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]decimal.Decimal{}
	for rows.Next() {
		var id uuid.UUID
		var d decimal.Decimal
		if err := rows.Scan(&id, &d); err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, rows.Err()
}

// AccountRequest is the body of POST /accounts and PATCH /accounts/{id}.
type AccountRequest struct {
	Code              string     `json:"code"`
	Name              string     `json:"name"`
	NameEn            string     `json:"name_en"`
	Category          string     `json:"category"`
	ParentID          *uuid.UUID `json:"parent_id"`
	IsHeader          bool       `json:"is_header"`
	Description       string     `json:"description"`
	BankName          string     `json:"bank_name"`
	BankAccountNumber string     `json:"bank_account_number"`
	BankAccountHolder string     `json:"bank_account_holder"`
	IsArchived        bool       `json:"is_archived"`
}

func (a AccountRequest) validate() error {
	f := map[string]string{}
	if strings.TrimSpace(a.Code) == "" {
		f["code"] = "required"
	}
	if strings.TrimSpace(a.Name) == "" {
		f["name"] = "required"
	}
	if _, ok := TypeCode[a.Category]; !ok {
		f["category"] = "invalid_category"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

func (h *handlers) createAccount(w http.ResponseWriter, r *http.Request) error {
	var req AccountRequest
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	var a sqlc.Account
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		a, err = CreateAccount(r.Context(), tx, req)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, a)
	return nil
}

// CreateAccount validates req and adds an account to the chart of the
// business in ctx, recording it in the audit trail. IsArchived is ignored.
func CreateAccount(ctx context.Context, q dbx.Querier, req AccountRequest) (sqlc.Account, error) {
	if err := req.validate(); err != nil {
		return sqlc.Account{}, err
	}
	b := tenancy.From(ctx)
	a, err := sqlc.New(q).InsertAccount(ctx, sqlc.InsertAccountParams{
		BusinessID: b.ID, Code: strings.TrimSpace(req.Code), Name: strings.TrimSpace(req.Name), NameEn: req.NameEn,
		Category: req.Category, ParentID: req.ParentID, IsHeader: req.IsHeader, Description: req.Description,
		BankName: req.BankName, BankAccountNumber: req.BankAccountNumber, BankAccountHolder: req.BankAccountHolder,
	})
	if err != nil {
		if dbx.IsUniqueViolation(err) {
			return a, httpjson.Conflict("code_taken", "an account with this code already exists")
		}
		return a, err
	}
	return a, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "account", EntityID: a.ID, Summary: a.Code + " " + a.Name})
}

func (h *handlers) updateAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req AccountRequest
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	var a sqlc.Account
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		a, err = UpdateAccount(r.Context(), tx, id, req)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, a)
	return nil
}

// UpdateAccount replaces every field of account id with req (the category
// is kept: it can't change once set), recording it in the audit trail.
func UpdateAccount(ctx context.Context, q dbx.Querier, id uuid.UUID, req AccountRequest) (sqlc.Account, error) {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	cur, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: id})
	if err != nil {
		return cur, httpjson.ErrNotFound
	}
	// The category can't change once set: it would silently move history
	// between report sections.
	req.Category = cur.Category
	if err := req.validate(); err != nil {
		return sqlc.Account{}, err
	}
	if req.ParentID != nil && *req.ParentID == id {
		return sqlc.Account{}, httpjson.Invalid(map[string]string{"parent_id": "self_parent"})
	}
	a, err := qs.UpdateAccount(ctx, sqlc.UpdateAccountParams{
		BusinessID: b.ID, ID: id, Code: strings.TrimSpace(req.Code), Name: strings.TrimSpace(req.Name), NameEn: req.NameEn,
		ParentID: req.ParentID, IsHeader: req.IsHeader, Description: req.Description, BankName: req.BankName,
		BankAccountNumber: req.BankAccountNumber, BankAccountHolder: req.BankAccountHolder, IsArchived: req.IsArchived,
	})
	if err != nil {
		if dbx.IsUniqueViolation(err) {
			return a, httpjson.Conflict("code_taken", "an account with this code already exists")
		}
		return a, err
	}
	return a, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "account", EntityID: a.ID, Summary: a.Code + " " + a.Name})
}

// AccountRequestFrom returns the request that saves a unchanged, the base
// for a partial update.
func AccountRequestFrom(a sqlc.Account) AccountRequest {
	return AccountRequest{Code: a.Code, Name: a.Name, NameEn: a.NameEn, Category: a.Category, ParentID: a.ParentID,
		IsHeader: a.IsHeader, Description: a.Description, BankName: a.BankName, BankAccountNumber: a.BankAccountNumber,
		BankAccountHolder: a.BankAccountHolder, IsArchived: a.IsArchived}
}

func (h *handlers) deleteAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	b := tenancy.From(r.Context())
	return dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		used, err := q.AccountHasLines(r.Context(), sqlc.AccountHasLinesParams{BusinessID: b.ID, AccountID: id})
		if err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("account_in_use", "this account has transactions; archive it instead")
		}
		if _, err := q.DeleteAccount(r.Context(), sqlc.DeleteAccountParams{BusinessID: b.ID, ID: id}); err != nil {
			return httpjson.Conflict("account_in_use", "this account is used by a mapping, a sub-account or a document; archive it instead")
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{Action: "delete", Entity: "account", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

// LedgerLine is one row of an account's general ledger.
type LedgerLine struct {
	EntryID      uuid.UUID       `json:"entry_id"`
	Number       string          `json:"number"`
	Date         time.Time       `json:"date"`
	SourceType   string          `json:"source_type"`
	SourceID     *uuid.UUID      `json:"source_id"`
	SourceNumber string          `json:"source_number"`
	Memo         string          `json:"memo"`
	Description  string          `json:"description"`
	ContactID    *uuid.UUID      `json:"contact_id"`
	Debit        decimal.Decimal `json:"debit"`
	Credit       decimal.Decimal `json:"credit"`
	Balance      decimal.Decimal `json:"balance"`
}

// AccountLedger returns the opening balance before from and the lines in
// [from, to] with a running balance (debit minus credit).
func AccountLedger(ctx context.Context, q dbx.Querier, businessID, accountID uuid.UUID, from, to time.Time) (decimal.Decimal, []LedgerLine, error) {
	var opening decimal.Decimal
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(sum(l.debit - l.credit), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND l.account_id = $2 AND e.date < $3`, businessID, accountID, from).Scan(&opening); err != nil {
		return opening, nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT e.id, e.number, e.date, e.source_type, e.source_id, e.source_number, e.memo, l.description, l.contact_id, l.debit, l.credit
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND l.account_id = $2 AND e.date BETWEEN $3 AND $4
		ORDER BY e.date, e.created_at, l.line_no`, businessID, accountID, from, to)
	if err != nil {
		return opening, nil, err
	}
	defer rows.Close()
	run := opening
	var out []LedgerLine
	for rows.Next() {
		var l LedgerLine
		if err := rows.Scan(&l.EntryID, &l.Number, &l.Date, &l.SourceType, &l.SourceID, &l.SourceNumber, &l.Memo, &l.Description, &l.ContactID, &l.Debit, &l.Credit); err != nil {
			return opening, nil, err
		}
		run = run.Add(l.Debit).Sub(l.Credit)
		l.Balance = run
		out = append(out, l)
	}
	return opening, out, rows.Err()
}

// DateRange reads ?from=&to= (YYYY-MM-DD), defaulting to the current month.
func DateRange(r *http.Request) (time.Time, time.Time) {
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, -1)
	if v, err := time.Parse("2006-01-02", r.URL.Query().Get("from")); err == nil {
		from = v
	}
	if v, err := time.Parse("2006-01-02", r.URL.Query().Get("to")); err == nil {
		to = v
	}
	return from, to
}

func (h *handlers) accountLedger(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	from, to := DateRange(r)
	opening, lines, err := AccountLedger(r.Context(), h.d.Pool, tenancy.From(r.Context()).ID, id, from, to)
	if err != nil {
		return err
	}
	if lines == nil {
		lines = []LedgerLine{}
	}
	httpjson.OK(w, map[string]any{"opening": opening, "lines": lines})
	return nil
}

func (h *handlers) listMappings(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListMappings(r.Context(), tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"keys": MappingKeys, "mappings": rows})
	return nil
}

func (h *handlers) setMapping(w http.ResponseWriter, r *http.Request) error {
	key := chi.URLParam(r, "key")
	known := false
	for _, k := range MappingKeys {
		known = known || k.Key == key
	}
	if !known {
		return httpjson.ErrNotFound
	}
	var req struct {
		AccountID uuid.UUID `json:"account_id"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		if _, err := q.GetAccount(r.Context(), sqlc.GetAccountParams{BusinessID: b.ID, ID: req.AccountID}); err != nil {
			return httpjson.Invalid(map[string]string{"account_id": "not_found"})
		}
		if err := q.UpsertMapping(r.Context(), sqlc.UpsertMappingParams{BusinessID: b.ID, Key: key, AccountID: req.AccountID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "account_mapping", Summary: key})
	})
	if err != nil {
		return err
	}
	return h.listMappings(w, r)
}

func (h *handlers) listJournals(w http.ResponseWriter, r *http.Request) error {
	from, to := DateRange(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	p := sqlc.ListEntriesParams{BusinessID: tenancy.From(r.Context()).ID, From: from, To: to, Limit: int32(limit), Offset: int32(offset)}
	if v := r.URL.Query().Get("source_type"); v != "" {
		p.SourceType = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListEntries(r.Context(), p)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) getJournal(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	q := sqlc.New(h.d.Pool)
	e, err := q.GetEntry(r.Context(), sqlc.GetEntryParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	lines, err := q.ListEntryLines(r.Context(), id)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"entry": e, "lines": lines})
	return nil
}

// JournalLineReq is a line in a manual journal.
type JournalLineReq struct {
	AccountID   uuid.UUID       `json:"account_id"`
	Debit       decimal.Decimal `json:"debit"`
	Credit      decimal.Decimal `json:"credit"`
	ContactID   *uuid.UUID      `json:"contact_id"`
	Description string          `json:"description"`
	// Opening balances only: a customer receivable or supplier payable line
	// becomes an open invoice or bill with this number, date and due date.
	Number  string     `json:"number,omitempty"`
	Date    datex.Date `json:"date,omitempty"`
	DueDate datex.Date `json:"due_date,omitempty"`
}

func (h *handlers) createJournal(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Date  string           `json:"date"`
		Memo  string           `json:"memo"`
		Lines []JournalLineReq `json:"lines"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	date, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return httpjson.Invalid(map[string]string{"date": "invalid_date"})
	}
	var id uuid.UUID
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		id, err = PostManual(r.Context(), tx, date, req.Memo, req.Lines)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, map[string]any{"id": id})
	return nil
}

// checkAccounts rejects header, archived or foreign accounts.
func checkAccounts(ctx context.Context, q dbx.Querier, lines []Line) error {
	b := tenancy.From(ctx)
	qs := sqlc.New(q)
	for i, l := range lines {
		a, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: l.AccountID})
		if err != nil {
			return httpjson.Invalid(map[string]string{"lines." + strconv.Itoa(i) + ".account_id": "not_found"})
		}
		if a.IsHeader || a.IsArchived {
			return httpjson.Invalid(map[string]string{"lines." + strconv.Itoa(i) + ".account_id": "header_or_archived"})
		}
	}
	return nil
}

func (h *handlers) reverseJournal(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req struct {
		Date string `json:"date"`
	}
	_ = httpjson.Decode(r, &req)
	var date *time.Time
	if v, err := time.Parse("2006-01-02", req.Date); err == nil {
		date = &v
	}
	var rev uuid.UUID
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		rev, err = ReverseManual(r.Context(), tx, id, date)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"id": rev})
	return nil
}

// Opening balances are one entry (source_type opening_balance) dated the day
// before the conversion date. The difference goes to Opening Balance Equity.
func (h *handlers) getOpening(w http.ResponseWriter, r *http.Request) error {
	b := tenancy.From(r.Context())
	var entryID uuid.UUID
	var date time.Time
	err := h.d.Pool.QueryRow(r.Context(), `SELECT id, date FROM journal_entries WHERE business_id = $1 AND source_type = 'opening_balance' AND reversed_by IS NULL AND reversal_of IS NULL ORDER BY created_at DESC LIMIT 1`, b.ID).Scan(&entryID, &date)
	if err != nil {
		if !dbx.IsNoRows(err) {
			return err
		}
	}
	docs, err := OpeningDocuments(r.Context(), h.d.Pool)
	if err != nil {
		return err
	}
	if entryID == uuid.Nil {
		httpjson.OK(w, map[string]any{"date": nil, "lines": []any{}, "documents": docs})
		return nil
	}
	lines, err := sqlc.New(h.d.Pool).ListEntryLines(r.Context(), entryID)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"date": date, "entry_id": entryID, "lines": lines, "documents": docs})
	return nil
}

// OpeningBalanceSource is the fixed source id per business for opening balances.
func OpeningBalanceSource(businessID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(businessID, []byte("opening_balance"))
}

func (h *handlers) setOpening(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Date  string           `json:"date"`
		Lines []JournalLineReq `json:"lines"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	date, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return httpjson.Invalid(map[string]string{"date": "invalid_date"})
	}
	if err := tenancy.CheckLockDate(r.Context(), date); err != nil {
		return err
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		_, err := SetOpeningBalances(r.Context(), tx, date, req.Lines)
		return err
	})
	if err != nil {
		return err
	}
	return h.getOpening(w, r)
}

// SetOpeningBalances replaces the business's opening balances with one
// entry (source_type opening_balance) dated date holding lines; any earlier
// opening entry is reversed. A debit/credit difference goes to Opening
// Balance Equity. It returns the new entry id.
func SetOpeningBalances(ctx context.Context, q dbx.Querier, date time.Time, req []JournalLineReq) (uuid.UUID, error) {
	if err := tenancy.CheckLockDate(ctx, date); err != nil {
		return uuid.Nil, err
	}
	b := tenancy.From(ctx)
	src := OpeningBalanceSource(b.ID)
	lines := make([]Line, 0, len(req)+1)
	docs, err := openingDocs(ctx, q, date, req)
	if err != nil {
		return uuid.Nil, err
	}
	for i, l := range req {
		if docs.taken[i] {
			continue
		}
		lines = append(lines, Line{AccountID: l.AccountID, Debit: l.Debit, Credit: l.Credit, ContactID: l.ContactID, Description: "Saldo awal"})
	}
	lines = Normalize(lines)
	if err := checkAccounts(ctx, q, lines); err != nil {
		return uuid.Nil, err
	}
	{
		cats := make([]string, 0, len(openingSubledgers))
		for c := range openingSubledgers {
			cats = append(cats, c)
		}
		sort.Strings(cats)
		for _, c := range cats {
			if err := openingSubledgers[c].Replace(ctx, q, docs.byCat[c]); err != nil {
				return uuid.Nil, err
			}
		}
	}
	d, c := Totals(lines)
	if diff := d.Sub(c); !diff.IsZero() {
		obe, err := Mapped(ctx, q, "opening_balance_equity")
		if err != nil {
			return uuid.Nil, err
		}
		lines = append(lines, Line{AccountID: obe, Credit: diff, Description: "Ekuitas saldo awal"})
	}
	id, err := Repost(ctx, q, Entry{Date: date, SourceType: "opening_balance", SourceID: &src, Memo: "Saldo awal", Lines: lines})
	if err != nil {
		return uuid.Nil, err
	}
	return id, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "opening_balance", EntityID: id, Summary: date.Format("2006-01-02")})
}

type openingSplit struct {
	taken map[int]bool
	byCat map[string][]OpeningDoc
}

// openingDocs picks the lines a subledger turns into documents: a debit on
// a customer's receivable account, a credit on a supplier's payable account.
func openingDocs(ctx context.Context, q dbx.Querier, date time.Time, req []JournalLineReq) (openingSplit, error) {
	out := openingSplit{taken: map[int]bool{}, byCat: map[string][]OpeningDoc{}}
	b := tenancy.From(ctx)
	for i, l := range req {
		if l.ContactID == nil {
			continue
		}
		a, err := sqlc.New(q).GetAccount(ctx, sqlc.GetAccountParams{BusinessID: b.ID, ID: l.AccountID})
		if err != nil {
			return out, httpjson.Invalid(map[string]string{"lines." + strconv.Itoa(i) + ".account_id": "not_found"})
		}
		sub, ok := openingSubledgers[a.Category]
		if !ok {
			continue
		}
		amt := l.Debit.Sub(l.Credit)
		if a.Category == "payable" {
			amt = amt.Neg()
		}
		if !amt.IsPositive() {
			continue
		}
		take, err := sub.Take(ctx, q, l.AccountID, *l.ContactID)
		if err != nil {
			return out, err
		}
		if !take {
			continue
		}
		d := OpeningDoc{Line: i, AccountID: l.AccountID, ContactID: *l.ContactID, Amount: amt, Number: strings.TrimSpace(l.Number),
			Date: date, DueDate: l.DueDate.Time}
		if !l.Date.IsZero() {
			d.Date = l.Date.Time
		}
		out.taken[i] = true
		out.byCat[a.Category] = append(out.byCat[a.Category], d)
	}
	return out, nil
}

func (h *handlers) listYearCloses(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListYearCloses(r.Context(), tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) closeYear(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		YearEnd string `json:"year_end"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	yearEnd, err := time.Parse("2006-01-02", req.YearEnd)
	if err != nil {
		return httpjson.Invalid(map[string]string{"year_end": "invalid_date"})
	}
	var id uuid.UUID
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		id, err = CloseYear(r.Context(), tx, yearEnd)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"entry_id": id})
	return nil
}

// CloseYear moves the net income of the fiscal year ending yearEnd into
// retained earnings with a closing entry, records the close and locks the
// books through yearEnd.
func CloseYear(ctx context.Context, tx pgx.Tx, yearEnd time.Time) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	q := sqlc.New(tx)
	biz, err := q.GetBusiness(ctx, b.ID)
	if err != nil {
		return uuid.Nil, err
	}
	start := time.Date(yearEnd.Year(), time.Month(biz.FiscalYearStart), 1, 0, 0, 0, 0, time.UTC)
	if start.After(yearEnd) {
		start = start.AddDate(-1, 0, 0)
	}
	if !start.AddDate(1, 0, -1).Equal(yearEnd) {
		return uuid.Nil, httpjson.Invalid(map[string]string{"year_end": "not_fiscal_year_end"})
	}
	accts, err := q.ListAccounts(ctx, b.ID)
	if err != nil {
		return uuid.Nil, err
	}
	bal, err := Balances(ctx, tx, b.ID, &start, yearEnd)
	if err != nil {
		return uuid.Nil, err
	}
	re, err := Mapped(ctx, tx, "retained_earnings")
	if err != nil {
		return uuid.Nil, err
	}
	var lines []Line
	net := money.Zero
	for _, a := range accts {
		if IsBalanceSheet(a.Category) {
			continue
		}
		v := bal[a.ID]
		if v.IsZero() {
			continue
		}
		lines = append(lines, Line{AccountID: a.ID, Credit: v, Description: "Tutup buku"})
		net = net.Add(v)
	}
	// net is debit-minus-credit of P&L accounts: negative means profit.
	lines = append(lines, Line{AccountID: re, Debit: net, Description: "Laba/rugi tahun berjalan"})
	src := uuid.NewSHA1(b.ID, []byte("year_close:"+yearEnd.Format("2006-01-02")))
	id, err := Post(ctx, tx, Entry{Date: yearEnd, SourceType: "year_close", SourceID: &src, Memo: "Tutup buku " + yearEnd.Format("2006"), Lines: lines})
	if err != nil {
		return uuid.Nil, err
	}
	var entryID *uuid.UUID
	if id != uuid.Nil {
		entryID = &id
	}
	if err := q.InsertYearClose(ctx, sqlc.InsertYearCloseParams{BusinessID: b.ID, YearEnd: yearEnd, EntryID: entryID, ClosedBy: &b.UserID}); err != nil {
		if dbx.IsUniqueViolation(err) {
			return uuid.Nil, httpjson.Conflict("already_closed", "this year is already closed")
		}
		return uuid.Nil, err
	}
	if biz.LockDate == nil || biz.LockDate.Before(yearEnd) {
		if err := q.SetLockDate(ctx, sqlc.SetLockDateParams{ID: b.ID, LockDate: &yearEnd}); err != nil {
			return uuid.Nil, err
		}
	}
	return id, audit.Record(ctx, tx, audit.Entry{Action: "close", Entity: "fiscal_year", Summary: yearEnd.Format("2006-01-02")})
}
