package sales

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/httpx/middleware"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MaxProof is the largest proof-of-payment upload on a claim.
const MaxProof = 5 << 20

// InvoiceSettings is the part of businesses.invoice_settings sales reads.
type InvoiceSettings struct {
	// PaymentNote is shown under the bank accounts on invoices and the
	// public page, e.g. "Cantumkan nomor faktur di berita transfer".
	PaymentNote string `json:"payment_note"`
	// BankAccountIDs are the cash/bank accounts (with bank name and number)
	// to show; default: the account mapped to bank_default.
	BankAccountIDs []uuid.UUID `json:"bank_account_ids"`
	// Reminders are days relative to the due date on which the daily job
	// emails a reminder for unpaid invoices (e.g. [-3, 1, 7]). Empty = off.
	Reminders    []int `json:"-"`
	HideBranding bool  `json:"hide_notulen_branding"`
}

// ParseInvoiceSettings reads the settings JSON. reminders may be a list of
// days or {"enabled": bool, "days": [...]}.
func ParseInvoiceSettings(raw []byte) InvoiceSettings {
	var s InvoiceSettings
	_ = json.Unmarshal(raw, &s)
	var r struct {
		Reminders json.RawMessage `json:"reminders"`
	}
	if json.Unmarshal(raw, &r) == nil && len(r.Reminders) > 0 {
		var days []int
		if json.Unmarshal(r.Reminders, &days) == nil {
			s.Reminders = days
		} else {
			var obj struct {
				Enabled bool  `json:"enabled"`
				Days    []int `json:"days"`
			}
			if json.Unmarshal(r.Reminders, &obj) == nil && obj.Enabled {
				s.Reminders = obj.Days
				if len(s.Reminders) == 0 {
					s.Reminders = []int{1, 7, 14}
				}
			}
		}
	}
	return s
}

// BankAccount is a bank account shown for payment.
type BankAccount struct {
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountHolder string `json:"account_holder"`
}

// paymentInstructions returns the bank accounts and note to show.
func paymentInstructions(ctx context.Context, q dbx.Querier, businessID uuid.UUID, s InvoiceSettings) ([]BankAccount, error) {
	ids := s.BankAccountIDs
	if len(ids) == 0 {
		var id uuid.UUID
		err := q.QueryRow(ctx, `SELECT account_id FROM account_mappings WHERE business_id = $1 AND key = 'bank_default'`, businessID).Scan(&id)
		if err == nil {
			ids = []uuid.UUID{id}
		} else if !dbx.IsNoRows(err) {
			return nil, err
		}
	}
	out := []BankAccount{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT name, bank_name, bank_account_number, bank_account_holder FROM accounts
		WHERE business_id = $1 AND id = ANY($2) AND category = 'cash_bank' ORDER BY code`, businessID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var a BankAccount
		if err := rows.Scan(&name, &a.BankName, &a.AccountNumber, &a.AccountHolder); err != nil {
			return nil, err
		}
		if a.AccountNumber == "" {
			continue // an account without a number is no use to a payer
		}
		if a.BankName == "" {
			a.BankName = name
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// businessContext returns ctx carrying the business as an anonymous actor,
// for public requests and background jobs.
func businessContext(ctx context.Context, q dbx.Querier, businessID uuid.UUID, actor string) (context.Context, tenancy.Business, sqlc.Business, error) {
	biz, err := sqlc.New(q).GetBusiness(ctx, businessID)
	if err != nil {
		return ctx, tenancy.Business{}, biz, err
	}
	b := tenancy.Business{ID: biz.ID, Name: biz.Name, Plan: biz.Plan, PlanUntil: biz.PlanUntil, LockDate: biz.LockDate, Locale: biz.Locale,
		UserName: actor, Role: "owner", Grants: tenancy.RoleDefaults("owner")}
	return audit.AsSystem(tenancy.With(ctx, b)), b, biz, nil
}

// MountPublic adds the public invoice page API under /api/v1/public.
func MountPublic(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := middleware.NewRateLimit(60, time.Minute, nil)
	claim := middleware.NewRateLimit(10, time.Hour, nil)
	r.With(view.Middleware).Method("GET", "/invoices/{token}", httpjson.Handler(h.publicInvoice))
	r.With(view.Middleware).Method("GET", "/invoices/{token}/pdf", httpjson.Handler(h.publicInvoicePDF))
	r.With(claim.Middleware).Method("POST", "/invoices/{token}/claim-paid", httpjson.Handler(h.publicClaim))
}

// publicLookup finds the open invoice for a token. Only a long random token
// opens the page; it stops working once the invoice is paid or void.
func (h *handlers) publicLookup(r *http.Request) (context.Context, tenancy.Business, sqlc.Business, *Invoice, error) {
	token := chi.URLParam(r, "token")
	var none tenancy.Business
	var nb sqlc.Business
	if len(token) < 40 || len(token) > 64 {
		return nil, none, nb, nil, httpjson.ErrNotFound
	}
	var id, bizID uuid.UUID
	var state string
	var total, paid money.D
	err := h.d.Pool.QueryRow(r.Context(), `SELECT id, business_id, state, total, paid_amount FROM sales_invoices WHERE share_token = $1`, token).
		Scan(&id, &bizID, &state, &total, &paid)
	if dbx.IsNoRows(err) || (err == nil && state != "posted") {
		return nil, none, nb, nil, httpjson.ErrNotFound
	}
	if err != nil {
		return nil, none, nb, nil, err
	}
	if paid.GreaterThanOrEqual(total) {
		return nil, none, nb, nil, httpjson.NewError(http.StatusGone, "invoice_paid", "this invoice has been paid")
	}
	ctx, b, biz, err := businessContext(r.Context(), h.d.Pool, bizID, "Pelanggan (tautan publik)")
	if err != nil {
		return nil, none, nb, nil, err
	}
	inv, err := GetInvoice(ctx, h.d.Pool, id)
	if err != nil {
		return nil, none, nb, nil, err
	}
	return ctx, b, biz, inv, nil
}

// PublicLine is an invoice line on the public page.
type PublicLine struct {
	Description string  `json:"description"`
	Qty         money.D `json:"qty"`
	Unit        string  `json:"unit"`
	UnitPrice   money.D `json:"unit_price"`
	Discount    money.D `json:"discount"`
	// Subtotal is the line amount before tax and before the document
	// discount (qty x price - line discount, tax taken out when prices
	// include tax).
	Subtotal money.D `json:"subtotal"`
	DPP      money.D `json:"dpp"`
	OtherDPP money.D `json:"other_dpp"`
	PPN      money.D `json:"ppn"`
	Total    money.D `json:"total"`
}

// PublicInvoice is GET /public/invoices/{token}.
type PublicInvoice struct {
	Business struct {
		Name      string `json:"name"`
		LegalName string `json:"legal_name"`
		Address   string `json:"address"`
		City      string `json:"city"`
		NPWP      string `json:"npwp"`
		Phone     string `json:"phone"`
		Email     string `json:"email"`
		LogoURL   string `json:"logo_url,omitempty"`
	} `json:"business"`
	Invoice struct {
		Number           string       `json:"number"`
		Date             datex.Date   `json:"date"`
		DueDate          datex.Date   `json:"due_date"`
		Status           string       `json:"status"`
		CustomerName     string       `json:"customer_name"`
		CustomerAddress  string       `json:"customer_address"`
		Reference        string       `json:"reference"`
		Notes            string       `json:"notes"`
		Terms            string       `json:"terms"`
		PricesIncludeTax bool         `json:"prices_include_tax"`
		TransactionCode  string       `json:"transaction_code"`
		FakturNumber     string       `json:"faktur_number"`
		Lines            []PublicLine `json:"lines"`
		Subtotal         money.D      `json:"subtotal"`
		Discount         money.D      `json:"discount"`
		DPP              money.D      `json:"dpp"`
		OtherDPP         money.D      `json:"other_dpp"`
		PPN              money.D      `json:"ppn"`
		PPnBM            money.D      `json:"ppnbm"`
		Total            money.D      `json:"total"`
		PaidAmount       money.D      `json:"paid_amount"`
		Balance          money.D      `json:"balance"`
	} `json:"invoice"`
	Payment struct {
		BankAccounts []BankAccount `json:"bank_accounts"`
		Note         string        `json:"note"`
	} `json:"payment"`
	ClaimPending bool `json:"claim_pending"`
	PoweredBy    bool `json:"powered_by"`
}

func unitCodes(ctx context.Context, q dbx.Querier, lines []Line) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, l := range lines {
		if l.UnitID != nil {
			ids = append(ids, *l.UnitID)
		}
	}
	if len(ids) == 0 {
		return out
	}
	rows, err := q.Query(ctx, `SELECT id, name FROM units WHERE business_id = $1 AND id = ANY($2)`, tenancy.From(ctx).ID, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var n string
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

func (h *handlers) publicInvoice(w http.ResponseWriter, r *http.Request) error {
	ctx, b, biz, inv, err := h.publicLookup(r)
	if err != nil {
		return err
	}
	if _, err := h.d.Pool.Exec(ctx, `UPDATE sales_invoices SET first_viewed_at = COALESCE(first_viewed_at, now()), last_viewed_at = now() WHERE id = $1`, inv.ID); err != nil {
		return err
	}
	var out PublicInvoice
	out.Business.Name, out.Business.LegalName, out.Business.Address, out.Business.City = biz.Name, biz.LegalName, biz.Address, biz.City
	out.Business.NPWP, out.Business.Phone, out.Business.Email = biz.Npwp, biz.Phone, biz.Email
	if biz.LogoKey != "" && h.d.Files != nil {
		if u, err := h.d.Files.PresignGet(ctx, biz.LogoKey, "", 30*time.Minute); err == nil {
			out.Business.LogoURL = u
		}
	}
	iv := &out.Invoice
	iv.Number, iv.Date, iv.DueDate, iv.Status = inv.Number, inv.Date, inv.DueDate, inv.Status
	iv.CustomerName, iv.CustomerAddress, iv.Reference, iv.Notes, iv.Terms = inv.ContactName, inv.BuyerAddress, inv.Reference, inv.Notes, inv.Terms
	iv.PricesIncludeTax, iv.TransactionCode, iv.FakturNumber = inv.inclusive(), inv.TransactionCode, inv.FakturNumber
	units := unitCodes(ctx, h.d.Pool, inv.Lines)
	iv.Lines = []PublicLine{}
	for _, l := range inv.Lines {
		iv.Lines = append(iv.Lines, PublicLine{Description: l.Description, Qty: l.Qty, Unit: units[nz(l.UnitID)], UnitPrice: l.UnitPrice,
			Discount: l.LineDiscount, Subtotal: preTaxSubtotal(l, inv.inclusive()), DPP: l.DPP, OtherDPP: l.OtherDPP, PPN: l.PPN, Total: l.Total})
	}
	iv.Subtotal, iv.Discount, iv.DPP, iv.OtherDPP, iv.PPN, iv.PPnBM = inv.Subtotal, inv.DiscountTotal, inv.DPP, inv.OtherDPP, inv.PPN, inv.PPnBM
	iv.Total, iv.PaidAmount, iv.Balance = inv.Total, inv.PaidAmount, inv.Balance
	settings := ParseInvoiceSettings(biz.InvoiceSettings)
	if out.Payment.BankAccounts, err = paymentInstructions(ctx, h.d.Pool, b.ID, settings); err != nil {
		return err
	}
	out.Payment.Note = settings.PaymentNote
	out.ClaimPending = inv.Status == "awaiting_bank"
	out.PoweredBy = !plans.For(h.d.Cfg, b).WhiteLabel
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) publicInvoicePDF(w http.ResponseWriter, r *http.Request) error {
	ctx, _, _, inv, err := h.publicLookup(r)
	if err != nil {
		return err
	}
	pdf, err := h.invoicePDFBytes(ctx, inv)
	if err != nil {
		return err
	}
	return writePDF(w, inv.Number, pdf)
}

// ClaimRequest is the "Saya sudah bayar" form.
type ClaimRequest struct {
	PayerName string     `json:"payer_name"`
	Amount    money.D    `json:"amount"`
	Date      datex.Date `json:"date"`
	Note      string     `json:"note"`
}

func (h *handlers) publicClaim(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxProof+1<<20)
	var req ClaimRequest
	var file io.Reader
	var fileName, fileType string
	var fileSize int64
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct == "multipart/form-data" {
		if err := r.ParseMultipartForm(MaxProof); err != nil {
			return httpjson.BadRequest("bad_upload", "the proof of payment must be at most 5 MB")
		}
		req.PayerName, req.Note = r.FormValue("payer_name"), r.FormValue("note")
		if v := r.FormValue("amount"); v != "" {
			a, err := money.Parse(v)
			if err != nil {
				return httpjson.Invalid(map[string]string{"amount": "invalid"})
			}
			req.Amount = a
		}
		if v := r.FormValue("date"); v != "" {
			d, err := datex.Parse(v)
			if err != nil {
				return httpjson.Invalid(map[string]string{"date": "invalid_date"})
			}
			req.Date = d
		}
		if f, hdr, err := r.FormFile("proof"); err == nil {
			defer f.Close()
			if hdr.Size > MaxProof {
				return httpjson.Invalid(map[string]string{"proof": "too_large"})
			}
			fileType = hdr.Header.Get("Content-Type")
			if fileType != "image/jpeg" && fileType != "image/png" && fileType != "application/pdf" && fileType != "image/webp" {
				return httpjson.Invalid(map[string]string{"proof": "invalid_type"})
			}
			file, fileName, fileSize = f, path.Base(hdr.Filename), hdr.Size
		}
	} else if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	req.PayerName, req.Note = strings.TrimSpace(req.PayerName), strings.TrimSpace(req.Note)
	f := map[string]string{}
	if req.PayerName == "" || len(req.PayerName) > 200 {
		f["payer_name"] = "required"
	}
	if !req.Amount.IsPositive() {
		f["amount"] = "must_be_positive"
	}
	if len(req.Note) > 1000 {
		f["note"] = "too_long"
	}
	if req.Date.IsZero() {
		req.Date = datex.Of(today())
	}
	if req.Date.After(today().AddDate(0, 0, 1)) {
		f["date"] = "in_future"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	ctx, b, _, inv, err := h.publicLookup(r)
	if err != nil {
		return err
	}
	var pending int
	if err := h.d.Pool.QueryRow(ctx, `SELECT count(*) FROM payment_claims WHERE invoice_id = $1 AND status = 'pending'`, inv.ID).Scan(&pending); err != nil {
		return err
	}
	if pending >= 3 {
		return httpjson.Conflict("claim_pending", "a payment confirmation is already waiting for the business to check")
	}
	var key string
	if file != nil {
		if h.d.Files == nil {
			return httpjson.NewError(http.StatusServiceUnavailable, "storage_unavailable", "file storage is not configured")
		}
		key = fmt.Sprintf("b/%s/claims/%s/%s", b.ID, uuid.NewString(), safeFile(fileName))
		if _, err := h.d.Files.Put(ctx, key, io.LimitReader(file, MaxProof), fileSize, fileType); err != nil {
			return err
		}
	}
	var id uuid.UUID
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO payment_claims (business_id, invoice_id, payer_name, amount, paid_date, note, proof_key, proof_file_name, proof_content_type, proof_size, client_ip)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, b.ID, inv.ID, req.PayerName, money.Round2(req.Amount), req.Date.Time, req.Note,
			key, fileName, fileType, fileSize, middleware.ClientIP(r)).Scan(&id); err != nil {
			return err
		}
		if fileSize > 0 {
			if _, err := tx.Exec(ctx, `UPDATE businesses SET storage_used_bytes = storage_used_bytes + $2 WHERE id = $1`, b.ID, fileSize); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "payment_claim", EntityID: id,
			Summary: inv.Number + " " + req.PayerName + " Rp" + req.Amount.StringFixed(0)})
	})
	if err != nil {
		if key != "" {
			_ = h.d.Files.Delete(ctx, key)
		}
		return err
	}
	httpjson.Created(w, map[string]any{"id": id, "status": "pending"})
	return nil
}

func safeFile(n string) string {
	var b strings.Builder
	for _, r := range n {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}

// ---- claims (business side) ----

// Claim is a payment claim from the public page.
type Claim struct {
	ID            uuid.UUID  `json:"id"`
	InvoiceID     uuid.UUID  `json:"invoice_id"`
	InvoiceNumber string     `json:"invoice_number"`
	ContactName   string     `json:"contact_name"`
	PayerName     string     `json:"payer_name"`
	Amount        money.D    `json:"amount"`
	PaidDate      datex.Date `json:"paid_date"`
	Note          string     `json:"note"`
	HasProof      bool       `json:"has_proof"`
	Status        string     `json:"status"`
	PaymentID     *uuid.UUID `json:"payment_id"`
	RejectReason  string     `json:"reject_reason"`
	CreatedAt     time.Time  `json:"created_at"`
}

func (h *handlers) listClaims(w http.ResponseWriter, r *http.Request) error {
	args := []any{tenancy.From(r.Context()).ID}
	where := ""
	if s := r.URL.Query().Get("status"); s != "" {
		args = append(args, s)
		where = " AND pc.status = $2"
	}
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT pc.id, pc.invoice_id, i.number, c.name, pc.payer_name, pc.amount, pc.paid_date, pc.note, pc.proof_key <> '', pc.status, pc.payment_id, pc.reject_reason, pc.created_at
		FROM payment_claims pc JOIN sales_invoices i ON i.id = pc.invoice_id JOIN contacts c ON c.id = i.contact_id
		WHERE pc.business_id = $1`+where+` ORDER BY pc.created_at DESC LIMIT 500`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Claim{}
	for rows.Next() {
		var x Claim
		if err := rows.Scan(&x.ID, &x.InvoiceID, &x.InvoiceNumber, &x.ContactName, &x.PayerName, &x.Amount, &x.PaidDate.Time, &x.Note, &x.HasProof,
			&x.Status, &x.PaymentID, &x.RejectReason, &x.CreatedAt); err != nil {
			return err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) claimProof(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var key, name string
	err = h.d.Pool.QueryRow(r.Context(), `SELECT proof_key, proof_file_name FROM payment_claims WHERE business_id = $1 AND id = $2`, tenancy.From(r.Context()).ID, id).Scan(&key, &name)
	if err != nil || key == "" || h.d.Files == nil {
		return httpjson.ErrNotFound
	}
	u, err := h.d.Files.PresignGet(r.Context(), key, name, 10*time.Minute)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]string{"url": u})
	return nil
}

// SettleClaim turns a pending payment claim into a recorded payment into
// bankAccountID (uuid.Nil = the bank_default account) on date (zero = the
// claimed date) for amount (zero = the claimed amount), marks the claim
// accepted and queues a payment receipt to the customer (skipped, with a
// log line, when the daily email cap is reached or the customer has no
// email). Anything beyond the invoice balance becomes customer credit.
// Bank reconciliation calls this when it matches a bank line to a claim.
// ctx must carry the business; tx is the caller's transaction.
func SettleClaim(ctx context.Context, d *app.Deps, tx pgx.Tx, claimID, bankAccountID uuid.UUID, date time.Time, amount money.D) (uuid.UUID, error) {
	b := tenancy.From(ctx)
	var invoiceID uuid.UUID
	var status, payer string
	var claimAmount money.D
	var claimDate time.Time
	err := tx.QueryRow(ctx, `SELECT invoice_id, status, payer_name, amount, paid_date FROM payment_claims WHERE business_id = $1 AND id = $2 FOR UPDATE`, b.ID, claimID).
		Scan(&invoiceID, &status, &payer, &claimAmount, &claimDate)
	if dbx.IsNoRows(err) {
		return uuid.Nil, httpjson.ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if status != "pending" {
		return uuid.Nil, httpjson.Conflict("claim_not_pending", "this claim was already accepted or rejected")
	}
	if amount.IsZero() {
		amount = claimAmount
	}
	if date.IsZero() {
		date = claimDate
	}
	inv, err := GetInvoice(ctx, tx, invoiceID)
	if err != nil {
		return uuid.Nil, err
	}
	if inv.State != "posted" {
		return uuid.Nil, httpjson.Conflict("not_payable", "the invoice of this claim is not open")
	}
	p := &Payment{Date: datex.Of(date), ContactID: inv.ContactID, PaymentMethod: "bank_transfer", Amount: &amount,
		Reference: "Konfirmasi " + payer, Notes: "Dari konfirmasi pembayaran pelanggan"}
	if bankAccountID != uuid.Nil {
		p.AccountID = &bankAccountID
	}
	if applied := minD(amount, inv.Balance); applied.IsPositive() {
		p.Lines = []PaymentLine{{InvoiceID: inv.ID, Amount: applied}}
	}
	if err := SavePayment(ctx, tx, p); err != nil {
		return uuid.Nil, err
	}
	var reviewer *uuid.UUID
	if b.UserID != uuid.Nil {
		reviewer = &b.UserID
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_claims SET status = 'accepted', payment_id = $2, reviewed_by = $3, reviewed_at = now() WHERE id = $1`,
		claimID, p.ID, reviewer); err != nil {
		return uuid.Nil, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "accept", Entity: "payment_claim", EntityID: claimID, Summary: inv.Number + " -> " + p.Number}); err != nil {
		return uuid.Nil, err
	}
	if err := SendReceipt(ctx, d, tx, p.ID); err != nil {
		return uuid.Nil, err
	}
	return p.ID, nil
}

func minD(a, b money.D) money.D {
	if a.LessThan(b) {
		return a
	}
	return b
}

func (h *handlers) acceptClaim(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		AccountID *uuid.UUID `json:"account_id"`
		Date      datex.Date `json:"date"`
		Amount    money.D    `json:"amount"`
	}
	if r.ContentLength != 0 {
		if err := httpjson.Decode(r, &req); err != nil {
			return err
		}
	}
	var paymentID uuid.UUID
	if err := h.tx(r, func(tx pgx.Tx) error {
		paymentID, err = SettleClaim(r.Context(), h.d, tx, id, nz(req.AccountID), req.Date.Time, req.Amount)
		return err
	}); err != nil {
		return err
	}
	p, err := GetPayment(r.Context(), h.d.Pool, paymentID)
	if err != nil {
		return err
	}
	httpjson.OK(w, p)
	return nil
}

func (h *handlers) rejectClaim(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if err := httpjson.Decode(r, &req); err != nil {
			return err
		}
	}
	b := tenancy.From(r.Context())
	err = h.tx(r, func(tx pgx.Tx) error {
		ct, err := tx.Exec(r.Context(), `UPDATE payment_claims SET status = 'rejected', reject_reason = $3, reviewed_by = $4, reviewed_at = now()
			WHERE business_id = $1 AND id = $2 AND status = 'pending'`, b.ID, id, strings.TrimSpace(req.Reason), b.UserID)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return httpjson.Conflict("claim_not_pending", "this claim is not pending")
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "reject", Entity: "payment_claim", EntityID: id, Summary: req.Reason})
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]string{"status": "rejected"})
	return nil
}

// preTaxSubtotal is a line's amount before tax and the document discount.
func preTaxSubtotal(l Line, inclusive bool) money.D {
	if !inclusive {
		return l.Gross.Sub(l.LineDiscount)
	}
	return exclusiveBeforeDocDiscount(l, true)
}
