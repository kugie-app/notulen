package contacts

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "contacts", Mount: Mount})
	app.SyncTable("contacts")
	shapes.TableModule["contacts"] = tenancy.ModContacts
}

type handlers struct{ d *app.Deps }

// Mount adds /contacts.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModContacts, tenancy.View)
	r.With(view).Method("GET", "/contacts", httpjson.Handler(h.list))
	r.With(tenancy.Require(tenancy.ModContacts, tenancy.Create)).Method("POST", "/contacts", httpjson.Handler(h.create))
	r.With(view).Method("GET", "/contacts/{id}", httpjson.Handler(h.get))
	r.With(tenancy.Require(tenancy.ModContacts, tenancy.Edit)).Method("PUT", "/contacts/{id}", httpjson.Handler(h.update))
	r.With(tenancy.Require(tenancy.ModContacts, tenancy.Delete)).Method("DELETE", "/contacts/{id}", httpjson.Handler(h.delete))
	r.With(view).Method("GET", "/contacts/{id}/balance", httpjson.Handler(h.balance))
	r.With(view).Method("GET", "/contacts/{id}/ledger", httpjson.Handler(h.ledger))
}

// Request is the body of POST and PUT /contacts.
type Request struct {
	Code               string   `json:"code"`
	Name               string   `json:"name"`
	Company            string   `json:"company"`
	IsCustomer         bool     `json:"is_customer"`
	IsSupplier         bool     `json:"is_supplier"`
	IsEmployee         bool     `json:"is_employee"`
	IsForeign          bool     `json:"is_foreign"`
	Emails             []string `json:"emails"`
	Phones             []string `json:"phones"`
	BillingAddress     string   `json:"billing_address"`
	BillingCity        string   `json:"billing_city"`
	BillingPostalCode  string   `json:"billing_postal_code"`
	ShippingAddress    string   `json:"shipping_address"`
	ShippingCity       string   `json:"shipping_city"`
	ShippingPostalCode string   `json:"shipping_postal_code"`
	TaxIdentity
	NPPKP                   string     `json:"nppkp"`
	IsPKP                   bool       `json:"is_pkp"`
	CountryCode             string     `json:"country_code"`
	TaxAddressSame          *bool      `json:"tax_address_same"`
	TaxAddress              string     `json:"tax_address"`
	PricesIncludeTax        bool       `json:"prices_include_tax"`
	SalesTransactionType    string     `json:"sales_transaction_type"`
	SalesTransactionCode    string     `json:"sales_transaction_code"`
	PurchaseTransactionType string     `json:"purchase_transaction_type"`
	PurchaseTransactionCode string     `json:"purchase_transaction_code"`
	PaymentTermsDays        int32      `json:"payment_terms_days"`
	CreditLimit             money.D    `json:"credit_limit"`
	ARAccountID             *uuid.UUID `json:"ar_account_id"`
	APAccountID             *uuid.UUID `json:"ap_account_id"`
	Notes                   string     `json:"notes"`
	IsArchived              bool       `json:"is_archived"`
	// RequiresInvoiceNumber: this supplier always issues an invoice, so its
	// bills can't be saved without the number.
	RequiresInvoiceNumber bool `json:"requires_invoice_number"`
}

func cleanList(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// normalizeCountry keeps the country and the foreign flag consistent: a
// country other than Indonesia makes the contact foreign; a foreign contact
// is never defaulted to Indonesia (its country stays empty until known), and
// a domestic one defaults to IDN. It returns an error code or "".
func normalizeCountry(req *Request) string {
	req.CountryCode = strings.ToUpper(strings.TrimSpace(req.CountryCode))
	switch {
	case req.CountryCode != "" && !countryCode.MatchString(req.CountryCode):
		return "invalid_country"
	case req.CountryCode != "" && req.CountryCode != "IDN":
		req.IsForeign = true
	case req.IsForeign && req.CountryCode == "IDN":
		req.CountryCode = ""
	case !req.IsForeign && req.CountryCode == "":
		req.CountryCode = "IDN"
	}
	if req.IsForeign && req.TaxIDType == "NPWP" && strings.TrimSpace(req.TaxIDNumber) == "" {
		req.TaxIDType = "OTHER"
	}
	return ""
}

var countryCode = regexp.MustCompile(`^[A-Z]{3}$`)

// normalize fills defaults and validates. It needs q to check accounts.
func (req *Request) normalize(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Code = strings.TrimSpace(req.Code)
	country := normalizeCountry(req)
	f := NormalizeTaxIdentity(&req.TaxIdentity, req.IsForeign)
	if country != "" {
		f["country_code"] = country
	}
	if req.Name == "" {
		f["name"] = "required"
	}
	if !req.IsCustomer && !req.IsSupplier && !req.IsEmployee {
		f["is_customer"] = "contact_type_required"
	}
	if req.TaxpayerName == "" {
		req.TaxpayerName = req.Company
		if req.TaxpayerName == "" {
			req.TaxpayerName = req.Name
		}
	}
	req.Emails, req.Phones = cleanList(req.Emails), cleanList(req.Phones)
	for i, e := range req.Emails {
		if !strings.Contains(e, "@") {
			f["emails."+strconv.Itoa(i)] = "invalid_email"
		}
	}
	if req.TaxAddressSame == nil {
		t := true
		req.TaxAddressSame = &t
	}
	if req.SalesTransactionType == "" {
		req.SalesTransactionType = "CTAS_INVOICE"
	}
	if req.PurchaseTransactionType == "" {
		req.PurchaseTransactionType = "CTAS_INVOICE"
	}
	if req.SalesTransactionCode == "" {
		req.SalesTransactionCode = "04"
	}
	if req.PurchaseTransactionCode == "" {
		req.PurchaseTransactionCode = "04"
	}
	if !tax.ValidSalesType(req.SalesTransactionType) {
		f["sales_transaction_type"] = "invalid_transaction_type"
	}
	if !tax.ValidPurchaseType(req.PurchaseTransactionType) {
		f["purchase_transaction_type"] = "invalid_transaction_type"
	}
	if !validTxCode(req.SalesTransactionCode) {
		f["sales_transaction_code"] = "invalid_transaction_code"
	}
	if !validTxCode(req.PurchaseTransactionCode) {
		f["purchase_transaction_code"] = "invalid_transaction_code"
	}
	if req.PaymentTermsDays < 0 {
		f["payment_terms_days"] = "negative"
	}
	if req.CreditLimit.IsNegative() {
		f["credit_limit"] = "negative"
	}
	qs := sqlc.New(q)
	check := func(field string, id *uuid.UUID, category string) {
		if id == nil {
			return
		}
		a, err := qs.GetAccount(ctx, sqlc.GetAccountParams{BusinessID: businessID, ID: *id})
		if err != nil || a.Category != category || a.IsHeader {
			f[field] = "invalid_account"
		}
	}
	check("ar_account_id", req.ARAccountID, "receivable")
	check("ap_account_id", req.APAccountID, "payable")
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

func (req *Request) params(businessID uuid.UUID) sqlc.UpdateContactParams {
	return sqlc.UpdateContactParams{
		BusinessID: businessID, Code: req.Code, Name: req.Name, Company: strings.TrimSpace(req.Company),
		IsCustomer: req.IsCustomer, IsSupplier: req.IsSupplier, IsEmployee: req.IsEmployee, IsForeign: req.IsForeign,
		Emails: req.Emails, Phones: req.Phones, BillingAddress: req.BillingAddress, BillingCity: req.BillingCity,
		BillingPostalCode: req.BillingPostalCode, ShippingAddress: req.ShippingAddress, ShippingCity: req.ShippingCity,
		ShippingPostalCode: req.ShippingPostalCode, TaxIDType: req.TaxIDType, TaxIDNumber: req.TaxIDNumber,
		TaxpayerName: req.TaxpayerName, Nitku: req.NITKU, Nppkp: strings.TrimSpace(req.NPPKP), IsPkp: req.IsPKP,
		CountryCode: req.CountryCode, TaxAddressSame: *req.TaxAddressSame, TaxAddress: req.TaxAddress,
		PricesIncludeTax: req.PricesIncludeTax, SalesTransactionType: req.SalesTransactionType,
		SalesTransactionCode: req.SalesTransactionCode, PurchaseTransactionType: req.PurchaseTransactionType,
		PurchaseTransactionCode: req.PurchaseTransactionCode, PaymentTermsDays: req.PaymentTermsDays,
		CreditLimit: money.Round2(req.CreditLimit), ArAccountID: req.ARAccountID, ApAccountID: req.APAccountID,
		Notes: req.Notes, IsArchived: req.IsArchived, RequiresInvoiceNumber: req.RequiresInvoiceNumber,
	}
}

func codeTaken(err error) error {
	if dbx.IsUniqueViolation(err) {
		return httpjson.Conflict("code_taken", "a contact with this code already exists")
	}
	return err
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	var req Request
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var c sqlc.Contact
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		c, err = Create(ctx, tx, req)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, c)
	return nil
}

// Create validates req and creates a contact for the business in ctx (an
// automatic code when req.Code is empty), recording it in the audit trail.
// POST /contacts and the importers use it.
func Create(ctx context.Context, q dbx.Querier, req Request) (sqlc.Contact, error) {
	b := tenancy.From(ctx)
	if err := req.normalize(ctx, q, b.ID); err != nil {
		return sqlc.Contact{}, err
	}
	if req.Code == "" {
		prefix := "C"
		switch {
		case req.IsCustomer:
		case req.IsSupplier:
			prefix = "V"
		default:
			prefix = "E"
		}
		code, err := NextCode(ctx, q, b.ID, prefix)
		if err != nil {
			return sqlc.Contact{}, err
		}
		req.Code = code
	}
	p := req.params(b.ID)
	c, err := sqlc.New(q).InsertContact(ctx, sqlc.InsertContactParams{
		BusinessID: p.BusinessID, Code: p.Code, Name: p.Name, Company: p.Company, IsCustomer: p.IsCustomer,
		IsSupplier: p.IsSupplier, IsEmployee: p.IsEmployee, IsForeign: p.IsForeign, Emails: p.Emails, Phones: p.Phones,
		BillingAddress: p.BillingAddress, BillingCity: p.BillingCity, BillingPostalCode: p.BillingPostalCode,
		ShippingAddress: p.ShippingAddress, ShippingCity: p.ShippingCity, ShippingPostalCode: p.ShippingPostalCode,
		TaxIDType: p.TaxIDType, TaxIDNumber: p.TaxIDNumber, TaxpayerName: p.TaxpayerName, Nitku: p.Nitku,
		Nppkp: p.Nppkp, IsPkp: p.IsPkp, CountryCode: p.CountryCode, TaxAddressSame: p.TaxAddressSame,
		TaxAddress: p.TaxAddress, PricesIncludeTax: p.PricesIncludeTax, SalesTransactionType: p.SalesTransactionType,
		SalesTransactionCode: p.SalesTransactionCode, PurchaseTransactionType: p.PurchaseTransactionType,
		PurchaseTransactionCode: p.PurchaseTransactionCode, PaymentTermsDays: p.PaymentTermsDays,
		CreditLimit: p.CreditLimit, ArAccountID: p.ArAccountID, ApAccountID: p.ApAccountID, Notes: p.Notes,
		RequiresInvoiceNumber: p.RequiresInvoiceNumber,
	})
	if err != nil {
		return c, codeTaken(err)
	}
	return c, audit.Record(ctx, q, audit.Entry{Action: "create", Entity: "contact", EntityID: c.ID, Summary: c.Code + " " + c.Name})
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req Request
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	var c sqlc.Contact
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) (err error) {
		c, err = Update(ctx, tx, id, req)
		return err
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, c)
	return nil
}

// Update replaces every field of contact id with req (PUT semantics: an
// empty code keeps the current code), recording it in the audit trail.
// PUT /contacts/{id} and the update_contact MCP tool use it.
func Update(ctx context.Context, q dbx.Querier, id uuid.UUID, req Request) (sqlc.Contact, error) {
	b := tenancy.From(ctx)
	cur, err := Get(ctx, q, b.ID, id)
	if err != nil {
		return cur, err
	}
	if err := req.normalize(ctx, q, b.ID); err != nil {
		return sqlc.Contact{}, err
	}
	if req.Code == "" {
		req.Code = cur.Code
	}
	p := req.params(b.ID)
	p.ID = id
	c, err := sqlc.New(q).UpdateContact(ctx, p)
	if err != nil {
		return c, codeTaken(err)
	}
	return c, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "contact", EntityID: c.ID, Summary: c.Code + " " + c.Name})
}

// RequestFrom returns the Request that saves c unchanged, the base for a
// partial update.
func RequestFrom(c sqlc.Contact) Request {
	same := c.TaxAddressSame
	return Request{
		Code: c.Code, Name: c.Name, Company: c.Company, IsCustomer: c.IsCustomer, IsSupplier: c.IsSupplier,
		IsEmployee: c.IsEmployee, IsForeign: c.IsForeign, Emails: c.Emails, Phones: c.Phones,
		BillingAddress: c.BillingAddress, BillingCity: c.BillingCity, BillingPostalCode: c.BillingPostalCode,
		ShippingAddress: c.ShippingAddress, ShippingCity: c.ShippingCity, ShippingPostalCode: c.ShippingPostalCode,
		NPPKP: c.Nppkp, IsPKP: c.IsPkp, CountryCode: c.CountryCode, TaxAddressSame: &same, TaxAddress: c.TaxAddress,
		PricesIncludeTax: c.PricesIncludeTax, SalesTransactionType: c.SalesTransactionType,
		SalesTransactionCode: c.SalesTransactionCode, PurchaseTransactionType: c.PurchaseTransactionType,
		PurchaseTransactionCode: c.PurchaseTransactionCode, PaymentTermsDays: c.PaymentTermsDays,
		CreditLimit: c.CreditLimit, ARAccountID: c.ArAccountID, APAccountID: c.ApAccountID, Notes: c.Notes,
		IsArchived: c.IsArchived, RequiresInvoiceNumber: c.RequiresInvoiceNumber, TaxIdentity: TaxIdentity{TaxIDType: c.TaxIDType, TaxIDNumber: c.TaxIDNumber, TaxpayerName: c.TaxpayerName, NITKU: c.Nitku},
	}
}

// List returns the contacts matching p with their AR/AP balances.
func List(ctx context.Context, q dbx.Querier, p sqlc.ListContactsParams) ([]ListRow, error) {
	rows, err := sqlc.New(q).ListContacts(ctx, p)
	if err != nil {
		return nil, err
	}
	return withBalances(ctx, q, p.BusinessID, rows)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	p := sqlc.ListContactsParams{BusinessID: tenancy.From(r.Context()).ID, IncludeArchived: q.Get("archived") == "true",
		Lim: int32(limit), Off: int32(offset)}
	if v := q.Get("type"); v != "" {
		p.Kind = &v
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		p.Search = &v
	}
	out, err := List(r.Context(), h.d.Pool, p)
	if err != nil {
		return err
	}
	if v := q.Get("with_counts"); v == "1" || v == "true" {
		counts, err := Counts(r.Context(), h.d.Pool, p.BusinessID, p.Search)
		if err != nil {
			return err
		}
		httpjson.OK(w, map[string]any{"rows": out, "counts": counts})
		return nil
	}
	httpjson.OK(w, out)
	return nil
}

// ListRow is a contact in GET /contacts with its open receivable and payable
// (as GetBalance computes them) and when its last journal entry was written.
type ListRow struct {
	sqlc.Contact
	Receivable     money.D    `json:"receivable"`
	Payable        money.D    `json:"payable"`
	LastActivityAt *time.Time `json:"last_activity_at"`
}

// withBalances adds balances to rows with one grouped query.
func withBalances(ctx context.Context, q dbx.Querier, businessID uuid.UUID, rows []sqlc.Contact) ([]ListRow, error) {
	out := make([]ListRow, len(rows))
	ids := make([]uuid.UUID, len(rows))
	idx := make(map[uuid.UUID]int, len(rows))
	for i, c := range rows {
		out[i] = ListRow{Contact: c, Receivable: money.Zero, Payable: money.Zero}
		ids[i] = c.ID
		idx[c.ID] = i
	}
	if len(rows) == 0 {
		return out, nil
	}
	bal, err := q.Query(ctx, `
		SELECT l.contact_id,
		       COALESCE(sum(l.debit - l.credit) FILTER (WHERE a.category = 'receivable'), 0),
		       COALESCE(sum(l.credit - l.debit) FILTER (WHERE a.category IN ('payable','credit_card')), 0),
		       max(e.created_at)
		FROM journal_lines l JOIN accounts a ON a.id = l.account_id JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.business_id = $1 AND l.contact_id = ANY($2)
		GROUP BY l.contact_id`, businessID, ids)
	if err != nil {
		return nil, err
	}
	defer bal.Close()
	for bal.Next() {
		var id uuid.UUID
		var rec, pay money.D
		var last *time.Time
		if err := bal.Scan(&id, &rec, &pay, &last); err != nil {
			return nil, err
		}
		i := idx[id]
		out[i].Receivable, out[i].Payable, out[i].LastActivityAt = rec, pay, last
	}
	return out, bal.Err()
}

// TypeCounts counts the business's contacts per list tab. Customers,
// suppliers, employees and all count active contacts; archived counts the
// archived ones.
type TypeCounts struct {
	All       int `json:"all"`
	Customers int `json:"customers"`
	Suppliers int `json:"suppliers"`
	Employees int `json:"employees"`
	Archived  int `json:"archived"`
}

// Counts returns TypeCounts, filtered by search like ListContacts when set.
func Counts(ctx context.Context, q dbx.Querier, businessID uuid.UUID, search *string) (TypeCounts, error) {
	var c TypeCounts
	err := q.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE NOT is_archived),
		       count(*) FILTER (WHERE NOT is_archived AND is_customer),
		       count(*) FILTER (WHERE NOT is_archived AND is_supplier),
		       count(*) FILTER (WHERE NOT is_archived AND is_employee),
		       count(*) FILTER (WHERE is_archived)
		FROM contacts
		WHERE business_id = $1
		  AND ($2::text IS NULL OR name ILIKE '%' || $2 || '%' OR company ILIKE '%' || $2 || '%' OR code ILIKE '%' || $2 || '%'
		       OR tax_id_number ILIKE '%' || $2 || '%' OR array_to_string(emails, ' ') ILIKE '%' || $2 || '%')`, businessID, search).
		Scan(&c.All, &c.Customers, &c.Suppliers, &c.Employees, &c.Archived)
	return c, err
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	c, err := Get(r.Context(), h.d.Pool, tenancy.From(r.Context()).ID, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, c)
	return nil
}

// delete removes a contact without transactions; otherwise it asks to archive.
func (h *handlers) delete(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	return dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		c, err := Get(ctx, tx, b.ID, id)
		if err != nil {
			return err
		}
		used, err := q.ContactHasLines(ctx, sqlc.ContactHasLinesParams{BusinessID: b.ID, ContactID: &id})
		if err != nil {
			return err
		}
		if used {
			return httpjson.Conflict("contact_in_use", "this contact has transactions; archive it instead")
		}
		if _, err := q.DeleteContact(ctx, sqlc.DeleteContactParams{BusinessID: b.ID, ID: id}); err != nil {
			if dbx.IsForeignKeyViolation(err) {
				return httpjson.Conflict("contact_in_use", "this contact is used by a document; archive it instead")
			}
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{Action: "delete", Entity: "contact", EntityID: id, Summary: c.Code + " " + c.Name}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

func (h *handlers) balance(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	b := tenancy.From(r.Context())
	if _, err := Get(r.Context(), h.d.Pool, b.ID, id); err != nil {
		return err
	}
	bal, err := GetBalance(r.Context(), h.d.Pool, b.ID, id)
	if err != nil {
		return err
	}
	httpjson.OK(w, bal)
	return nil
}

// LedgerLine is one AR/AP line of a contact's statement.
type LedgerLine struct {
	ledger.LedgerLine
	AccountCode     string `json:"account_code"`
	AccountName     string `json:"account_name"`
	AccountCategory string `json:"account_category"`
}

// ledger lists the contact's AR and AP lines in [from, to] with a running
// balance (receivable positive, payable negative).
func (h *handlers) ledger(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	ctx := r.Context()
	b := tenancy.From(ctx)
	if _, err := Get(ctx, h.d.Pool, b.ID, id); err != nil {
		return err
	}
	from, to := ledger.DateRange(r)
	const cats = `a.category IN ('receivable','payable','credit_card')`
	var opening money.D
	if err := h.d.Pool.QueryRow(ctx, `
		SELECT COALESCE(sum(l.debit - l.credit), 0) FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND l.contact_id = $2 AND e.date < $3 AND `+cats, b.ID, id, from).Scan(&opening); err != nil {
		return err
	}
	rows, err := h.d.Pool.Query(ctx, `
		SELECT e.id, e.number, e.date, e.source_type, e.source_id, e.source_number, e.memo, l.description, l.contact_id,
		       l.debit, l.credit, a.code, a.name, a.category
		FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND l.contact_id = $2 AND e.date BETWEEN $3 AND $4 AND `+cats+`
		ORDER BY e.date, e.created_at, l.line_no`, b.ID, id, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	run := opening
	out := []LedgerLine{}
	for rows.Next() {
		var l LedgerLine
		if err := rows.Scan(&l.EntryID, &l.Number, &l.Date, &l.SourceType, &l.SourceID, &l.SourceNumber, &l.Memo, &l.Description,
			&l.ContactID, &l.Debit, &l.Credit, &l.AccountCode, &l.AccountName, &l.AccountCategory); err != nil {
			return err
		}
		run = run.Add(l.Debit).Sub(l.Credit)
		l.Balance = run
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"opening": opening, "closing": run, "lines": out})
	return nil
}
