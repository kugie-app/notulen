// Package businesses serves the business profile and settings, members and
// invites, the audit trail, file attachments and the Kugie admin console.
package businesses

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

	"github.com/kugie-app/notulen/apps/api/internal/account"
	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
	"github.com/kugie-app/notulen/apps/api/internal/toolleads"
)

type handlers struct{ d *app.Deps }

// UserRoutes are authenticated routes outside any business: create a
// business, accept an invite. Mounted at /api/v1.
// PublicRoutes need no session: the invite preview shown before sign-in.
func PublicRoutes(r chi.Router, d *app.Deps) {
	h := &handlers{d: d}
	r.Method("GET", "/invites/preview", httpjson.Handler(h.previewInvite))
}

func UserRoutes(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	r.Method("POST", "/businesses", httpjson.Handler(h.create))
	r.Method("POST", "/invites/accept", httpjson.Handler(h.acceptInvite))
	r.Route("/admin", func(a chi.Router) {
		a.Use(h.adminOnly)
		a.Method("GET", "/businesses", httpjson.Handler(h.adminList))
		a.Method("PUT", "/businesses/{id}/plan", httpjson.Handler(h.adminSetPlan))
		a.Method("PUT", "/businesses/{id}/sender-domain", httpjson.Handler(h.adminSetSenderDomain))
		toolleads.AdminRoutes(a, d)
	})
}

// Mount adds the business-scoped routes.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	r.Method("GET", "/", httpjson.Handler(h.get))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("PATCH", "/", httpjson.Handler(h.updateProfile))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("PUT", "/logo", httpjson.Handler(h.putLogo))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("POST", "/logo", httpjson.Handler(h.putLogo))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("DELETE", "/logo", httpjson.Handler(h.deleteLogo))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("PUT", "/invoice-settings", httpjson.Handler(h.updateInvoiceSettings))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.Edit)).Method("PUT", "/branding", httpjson.Handler(h.updateBranding))
	r.With(tenancy.Require(tenancy.ModLedger, tenancy.Edit)).Method("PUT", "/lock-date", httpjson.Handler(h.setLockDate))

	r.Route("/members", func(m chi.Router) {
		m.Use(tenancy.Require(tenancy.ModUsers, tenancy.View))
		m.Method("GET", "/", httpjson.Handler(h.listMembers))
		m.With(tenancy.Require(tenancy.ModUsers, tenancy.Edit)).Method("PATCH", "/{id}", httpjson.Handler(h.updateMember))
		m.With(tenancy.Require(tenancy.ModUsers, tenancy.Delete)).Method("DELETE", "/{id}", httpjson.Handler(h.removeMember))
	})
	r.Route("/invites", func(m chi.Router) {
		m.Use(tenancy.Require(tenancy.ModUsers, tenancy.Create))
		m.Method("GET", "/", httpjson.Handler(h.listInvites))
		m.Method("POST", "/", httpjson.Handler(h.invite))
		m.Method("DELETE", "/{id}", httpjson.Handler(h.revokeInvite))
	})
	r.Method("GET", "/permissions", httpjson.Handler(h.permissions))
	r.With(tenancy.Require(tenancy.ModSettings, tenancy.View)).Method("GET", "/audit", httpjson.Handler(h.listAudit))

	r.Method("POST", "/attachments", httpjson.Handler(h.upload))
	r.Method("GET", "/attachments", httpjson.Handler(h.listAttachments))
	r.Method("GET", "/attachments/{id}/download", httpjson.Handler(h.download))
	r.Method("DELETE", "/attachments/{id}", httpjson.Handler(h.deleteAttachment))
}

// Profile is the business as the web app sees it.
type Profile struct {
	sqlc.Business
	Role            string          `json:"role"`
	Grants          tenancy.Grants  `json:"grants"`
	IsPro           bool            `json:"is_pro"`
	StorageLimit    int64           `json:"storage_limit_bytes"`
	Limits          plans.Limits    `json:"limits"`
	InvoiceSettings json.RawMessage `json:"invoice_settings"`
	LogoURL         string          `json:"logo_url,omitempty"`
}

func (h *handlers) profile(r *http.Request) (Profile, error) {
	b := tenancy.From(r.Context())
	row, err := sqlc.New(h.d.Pool).GetBusiness(r.Context(), b.ID)
	if err != nil {
		return Profile{}, err
	}
	lim := plans.For(h.d.Cfg, b)
	return Profile{Business: row, Role: b.Role, Grants: b.Grants, IsPro: lim.Plan == plans.Pro, StorageLimit: lim.StorageBytes, Limits: lim, InvoiceSettings: row.InvoiceSettings,
		LogoURL: LogoURL(r.Context(), h.d, row.LogoKey)}, nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) error {
	p, err := h.profile(r)
	if err != nil {
		return err
	}
	httpjson.OK(w, p)
	return nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name        string `json:"name"`
		Sells       string `json:"sells"`
		TeamSize    string `json:"team_size"`
		RevenueBand string `json:"revenue_band"`
		Locale      string `json:"locale"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Name) == "" {
		return httpjson.Invalid(map[string]string{"name": "required"})
	}
	uid, _ := auth.UserIDFromContext(r.Context())
	var id uuid.UUID
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) (err error) {
		id, err = account.CreateBusiness(r.Context(), tx, uid, account.NewBusiness{Name: req.Name, Sells: req.Sells, TeamSize: req.TeamSize, RevenueBand: req.RevenueBand, Locale: req.Locale})
		return err
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, map[string]any{"id": id})
	return nil
}

// ProfileInput is the editable business profile (PATCH / replaces it whole).
type ProfileInput struct {
	Name            string     `json:"name"`
	LegalName       string     `json:"legal_name"`
	NPWP            string     `json:"npwp"`
	NITKU           string     `json:"nitku"`
	IsPKP           bool       `json:"is_pkp"`
	PKPSince        datex.Date `json:"pkp_since"`
	Address         string     `json:"address"`
	City            string     `json:"city"`
	Phone           string     `json:"phone"`
	Email           string     `json:"email"`
	FiscalYearStart int16      `json:"fiscal_year_start"`
	Locale          string     `json:"locale"`
}

// ProfileOf is the current profile of a business, to patch.
func ProfileOf(biz sqlc.Business) ProfileInput {
	in := ProfileInput{Name: biz.Name, LegalName: biz.LegalName, NPWP: biz.Npwp, NITKU: biz.Nitku, IsPKP: biz.IsPkp,
		Address: biz.Address, City: biz.City, Phone: biz.Phone, Email: biz.Email, FiscalYearStart: biz.FiscalYearStart, Locale: biz.Locale}
	if biz.PkpSince != nil {
		in.PKPSince = datex.Of(*biz.PkpSince)
	}
	return in
}

// UpdateProfile validates and saves the profile of the business in ctx.
func UpdateProfile(ctx context.Context, q dbx.Querier, req ProfileInput) error {
	fields := map[string]string{}
	if strings.TrimSpace(req.Name) == "" {
		fields["name"] = "required"
	}
	npwp := digits(req.NPWP)
	if npwp != "" && len(npwp) != 15 && len(npwp) != 16 {
		fields["npwp"] = "npwp_length"
	}
	if len(npwp) == 15 {
		npwp = "0" + npwp // NPWP15 becomes NPWP16 with a leading zero
	}
	nitku := digits(req.NITKU)
	if nitku == "" && npwp != "" {
		nitku = npwp + "000000"
	}
	if nitku != "" && len(nitku) != 22 {
		fields["nitku"] = "nitku_length"
	}
	if req.FiscalYearStart == 0 {
		req.FiscalYearStart = 1
	}
	if req.FiscalYearStart < 1 || req.FiscalYearStart > 12 {
		fields["fiscal_year_start"] = "invalid_month"
	}
	if e := strings.TrimSpace(req.Email); e != "" && !strings.Contains(e, "@") {
		fields["email"] = "invalid_email"
	}
	if len(fields) > 0 {
		return httpjson.Invalid(fields)
	}
	b := tenancy.From(ctx)
	_, err := sqlc.New(q).UpdateBusinessProfile(ctx, sqlc.UpdateBusinessProfileParams{
		ID: b.ID, Name: strings.TrimSpace(req.Name), LegalName: strings.TrimSpace(req.LegalName), Npwp: npwp, Nitku: nitku,
		IsPkp: req.IsPKP, PkpSince: req.PKPSince.Ptr(), Address: strings.TrimSpace(req.Address), City: strings.TrimSpace(req.City),
		Phone: strings.TrimSpace(req.Phone), Email: strings.TrimSpace(req.Email), FiscalYearStart: req.FiscalYearStart, Locale: localeOr(req.Locale),
	})
	if err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "business", EntityID: b.ID, Summary: "business profile"})
}

func (h *handlers) updateProfile(w http.ResponseWriter, r *http.Request) error {
	var req ProfileInput
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return UpdateProfile(r.Context(), tx, req) })
	if err != nil {
		return err
	}
	return h.get(w, r)
}

func (h *handlers) updateInvoiceSettings(w http.ResponseWriter, r *http.Request) error {
	var raw json.RawMessage
	if err := httpjson.Decode(r, &raw); err != nil {
		return err
	}
	var settings map[string]any
	if json.Unmarshal(raw, &settings) != nil {
		return httpjson.BadRequest("bad_json", "invoice settings must be an object")
	}
	b := tenancy.From(r.Context())
	// White label is Pro only: Free always shows the Notulen line.
	if !plans.For(h.d.Cfg, b).WhiteLabel {
		settings["hide_notulen_branding"] = false
	}
	out, _ := json.Marshal(settings)
	if _, err := sqlc.New(h.d.Pool).UpdateInvoiceSettings(r.Context(), sqlc.UpdateInvoiceSettingsParams{ID: b.ID, InvoiceSettings: out}); err != nil {
		return err
	}
	return h.get(w, r)
}

func (h *handlers) updateBranding(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		CustomDomain string `json:"custom_domain"`
		SenderEmail  string `json:"sender_email"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	lim := plans.For(h.d.Cfg, b)
	if (!lim.CustomDomain && req.CustomDomain != "") || (!lim.SenderDomain && req.SenderEmail != "") {
		return plans.ErrProRequired("custom domain and sender email are part of Notulen Pro")
	}
	sender := strings.ToLower(strings.TrimSpace(req.SenderEmail))
	if sender != "" && (!strings.Contains(sender, "@") || strings.ContainsAny(sender, " <>\r\n")) {
		return httpjson.Invalid(map[string]string{"sender_email": "invalid_email"})
	}
	// Changing the sender address clears the verified flag until a Kugie
	// admin confirms the new domain with the mail provider.
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		if _, err := sqlc.New(tx).SetBrandingAndSender(r.Context(), sqlc.SetBrandingAndSenderParams{ID: b.ID, CustomDomain: strings.ToLower(strings.TrimSpace(req.CustomDomain)), SenderEmail: sender}); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "business", EntityID: b.ID, Summary: "branding"})
	})
	if err != nil {
		return err
	}
	return h.get(w, r)
}

func (h *handlers) setLockDate(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		LockDate datex.Date `json:"lock_date"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	b := tenancy.From(r.Context())
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		if err := sqlc.New(tx).SetLockDate(r.Context(), sqlc.SetLockDateParams{ID: b.ID, LockDate: req.LockDate.Ptr()}); err != nil {
			return err
		}
		s := "unlocked"
		if !req.LockDate.IsZero() {
			s = "locked through " + req.LockDate.Format("2006-01-02")
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "lock", Entity: "business", EntityID: b.ID, Summary: s})
	})
	if err != nil {
		return err
	}
	return h.get(w, r)
}

func (h *handlers) listMembers(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListMembers(r.Context(), tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

var roles = map[string]bool{"admin": true, "accountant": true, "staff": true, "viewer": true, "employee": true}

func (h *handlers) updateMember(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req struct {
		Role        string          `json:"role"`
		Permissions json.RawMessage `json:"permissions"`
		// BackdateLimitDays: absent leaves it, null clears it, a number of
		// days (0-3650) sets the member's transaction date lock.
		BackdateLimitDays json.RawMessage `json:"backdate_limit_days"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	setBackdate, backdate, err := parseBackdate(req.BackdateLimitDays)
	if err != nil {
		return err
	}
	if !roles[req.Role] && req.Role != "owner" {
		return httpjson.Invalid(map[string]string{"role": "invalid_role"})
	}
	b := tenancy.From(r.Context())
	if req.Role == "owner" && b.Role != "owner" {
		return httpjson.ErrForbidden
	}
	var perms []byte
	if len(req.Permissions) > 0 && string(req.Permissions) != "null" {
		var g tenancy.Grants
		if json.Unmarshal(req.Permissions, &g) != nil {
			return httpjson.Invalid(map[string]string{"permissions": "invalid"})
		}
		if f := tenancy.ValidateGrants(g); len(f) > 0 {
			return httpjson.Invalid(f)
		}
		perms, _ = json.Marshal(g)
	}
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		m, err := q.UpdateMembership(r.Context(), sqlc.UpdateMembershipParams{BusinessID: b.ID, ID: id, Role: req.Role, Permissions: perms})
		if err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if n, err := q.CountOwners(r.Context(), b.ID); err != nil || n == 0 {
			return httpjson.Conflict("last_owner", "a business needs at least one owner")
		}
		summary := "role " + req.Role
		if setBackdate {
			if _, err := tx.Exec(r.Context(), `UPDATE memberships SET backdate_limit_days = $3 WHERE business_id = $1 AND id = $2`, b.ID, m.ID, backdate); err != nil {
				return err
			}
			if backdate == nil {
				summary += ", no backdate limit"
			} else {
				summary += fmt.Sprintf(", backdate limit %d days", *backdate)
			}
		}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "update", Entity: "membership", EntityID: m.ID, Summary: summary})
	})
	if err != nil {
		return err
	}
	return h.listMembers(w, r)
}

// parseBackdate reads the optional backdate_limit_days field.
func parseBackdate(raw json.RawMessage) (set bool, days *int, err error) {
	if len(raw) == 0 {
		return false, nil, nil
	}
	if string(raw) == "null" {
		return true, nil, nil
	}
	var n int
	if json.Unmarshal(raw, &n) != nil || n < 0 || n > 3650 {
		return false, nil, httpjson.Invalid(map[string]string{"backdate_limit_days": "invalid"})
	}
	return true, &n, nil
}

func (h *handlers) removeMember(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	b := tenancy.From(r.Context())
	return dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).DeleteMembership(r.Context(), sqlc.DeleteMembershipParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.Conflict("cannot_remove", "member not found, or is an owner")
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{Action: "delete", Entity: "membership", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

func (h *handlers) listInvites(w http.ResponseWriter, r *http.Request) error {
	rows, err := sqlc.New(h.d.Pool).ListInvites(r.Context(), tenancy.From(r.Context()).ID)
	if err != nil {
		return err
	}
	type inv struct {
		ID        uuid.UUID `json:"id"`
		Email     string    `json:"email"`
		Role      string    `json:"role"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	out := make([]inv, 0, len(rows))
	for _, i := range rows {
		out = append(out, inv{i.ID, i.Email, i.Role, i.ExpiresAt})
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) invite(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if !roles[req.Role] {
		return httpjson.Invalid(map[string]string{"role": "invalid_role"})
	}
	if !strings.Contains(req.Email, "@") {
		return httpjson.Invalid(map[string]string{"email": "invalid_email"})
	}
	b := tenancy.From(r.Context())
	plain, hash, err := auth.GenerateToken()
	if err != nil {
		return err
	}
	return dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		inv, err := sqlc.New(tx).CreateInvite(r.Context(), sqlc.CreateInviteParams{
			BusinessID: b.ID, Email: req.Email, Role: req.Role, TokenHash: hash, InvitedBy: &b.UserID, ExpiresAt: time.Now().Add(14 * 24 * time.Hour),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/invite?token=%s", h.d.Cfg.AppBaseURL, plain)
		msg, err := email.Render("invite", b.Locale, map[string]any{"Inviter": b.UserName, "Business": b.Name, "Role": req.Role, "URL": url}, app.Footer(b))
		if err != nil {
			return err
		}
		if err := h.d.SendEmail(r.Context(), tx, email.Message{Sender: email.SenderNotifications, To: []string{req.Email}, Subject: msg.Subject, HTML: msg.HTML, Text: msg.Text, MessageID: "invite-" + inv.ID.String()}); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{Action: "create", Entity: "invite", EntityID: inv.ID, Summary: req.Email + " as " + req.Role}); err != nil {
			return err
		}
		httpjson.Created(w, map[string]any{"id": inv.ID})
		return nil
	})
}

func (h *handlers) revokeInvite(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	if _, err := sqlc.New(h.d.Pool).RevokeInvite(r.Context(), sqlc.RevokeInviteParams{BusinessID: tenancy.From(r.Context()).ID, ID: id}); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *handlers) previewInvite(w http.ResponseWriter, r *http.Request) error {
	hash, err := auth.HashToken(r.URL.Query().Get("token"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	inv, err := sqlc.New(h.d.Pool).GetInviteByToken(r.Context(), hash)
	if err != nil {
		if dbx.IsNoRows(err) {
			return httpjson.ErrNotFound
		}
		return err
	}
	httpjson.OK(w, map[string]any{"business_name": inv.BusinessName, "email": inv.Email, "role": inv.Role})
	return nil
}

func (h *handlers) acceptInvite(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Token string `json:"token"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	hash, err := auth.HashToken(req.Token)
	if err != nil {
		return httpjson.ErrNotFound
	}
	uid, _ := auth.UserIDFromContext(r.Context())
	var bizID uuid.UUID
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		inv, err := q.GetInviteByToken(r.Context(), hash)
		if err != nil {
			if dbx.IsNoRows(err) {
				return httpjson.ErrNotFound
			}
			return err
		}
		if _, err := q.CreateMembership(r.Context(), sqlc.CreateMembershipParams{BusinessID: inv.BusinessID, UserID: uid, Role: inv.Role}); err != nil {
			return err
		}
		bizID = inv.BusinessID
		return q.AcceptInvite(r.Context(), inv.ID)
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"business_id": bizID})
	return nil
}

func (h *handlers) permissions(w http.ResponseWriter, r *http.Request) error {
	roles := map[string]tenancy.Grants{}
	for _, role := range []string{"owner", "admin", "accountant", "staff", "viewer", "employee"} {
		roles[role] = tenancy.RoleDefaults(role)
	}
	httpjson.OK(w, map[string]any{"modules": tenancy.AllModules, "roles": roles, "mine": tenancy.From(r.Context()).Grants})
	return nil
}

func (h *handlers) listAudit(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	p := sqlc.ListAuditParams{BusinessID: tenancy.From(r.Context()).ID, Limit: 100}
	if v := q.Get("entity"); v != "" {
		p.Entity = &v
	}
	if v, err := uuid.Parse(q.Get("entity_id")); err == nil {
		p.EntityID = &v
	}
	if v := q.Get("actor_type"); v != "" {
		p.ActorType = &v
	}
	if v, err := strconv.ParseInt(q.Get("before"), 10, 64); err == nil {
		p.BeforeID = &v
	}
	rows, err := sqlc.New(h.d.Pool).ListAudit(r.Context(), p)
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

// MaxUpload is the per-file limit.
const MaxUpload = 25 << 20

func (h *handlers) upload(w http.ResponseWriter, r *http.Request) error {
	if h.d.Files == nil {
		return httpjson.NewError(http.StatusServiceUnavailable, "storage_unavailable", "file storage is not configured")
	}
	b := tenancy.From(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, MaxUpload+1<<20)
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return httpjson.BadRequest("bad_upload", "send the file as multipart field 'file' (max 25 MB)")
	}
	defer file.Close()
	entity := r.FormValue("entity")
	if err := checkAttach(b, entity); err != nil {
		return err
	}
	var entityID *uuid.UUID
	if v, err := uuid.Parse(r.FormValue("entity_id")); err == nil {
		entityID = &v
	}
	if err := app.CheckFile(r.Context(), h.d.Pool, app.FileAdd, app.File{Entity: entity, EntityID: entityID, UploadedBy: &b.UserID}); err != nil {
		return err
	}
	q := sqlc.New(h.d.Pool)
	biz, err := q.GetBusiness(r.Context(), b.ID)
	if err != nil {
		return err
	}
	if biz.StorageUsedBytes+hdr.Size > plans.For(h.d.Cfg, b).StorageBytes {
		return httpjson.NewError(http.StatusPaymentRequired, "storage_full", "storage is full for this plan")
	}
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	key := fmt.Sprintf("b/%s/%s/%s", b.ID, uuid.NewString(), safeName(hdr.Filename))
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := h.d.Files.Put(r.Context(), key, io.LimitReader(file, MaxUpload), hdr.Size, ct); err != nil {
		return err
	}
	var att sqlc.Attachment
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		qq := sqlc.New(tx)
		att, err = qq.CreateAttachment(r.Context(), sqlc.CreateAttachmentParams{
			BusinessID: b.ID, ObjectKey: key, FileName: hdr.Filename, ContentType: ct, SizeBytes: hdr.Size,
			Entity: entity, EntityID: entityID, UploadedBy: &b.UserID, Sha256: hex.EncodeToString(sum.Sum(nil)),
		})
		if err != nil {
			return err
		}
		_, err = qq.AddStorageUsed(r.Context(), sqlc.AddStorageUsedParams{ID: b.ID, StorageUsedBytes: hdr.Size})
		return err
	})
	if err != nil {
		_ = h.d.Files.Delete(r.Context(), key)
		return err
	}
	httpjson.Created(w, att)
	return nil
}

func (h *handlers) listAttachments(w http.ResponseWriter, r *http.Request) error {
	if err := requireAttachmentView(r); err != nil {
		return err
	}
	id, err := uuid.Parse(r.URL.Query().Get("entity_id"))
	if err != nil {
		return httpjson.Invalid(map[string]string{"entity_id": "required"})
	}
	if err := app.CheckFile(r.Context(), h.d.Pool, app.FileView, app.File{Entity: r.URL.Query().Get("entity"), EntityID: &id}); err != nil {
		return err
	}
	rows, err := sqlc.New(h.d.Pool).ListAttachments(r.Context(), sqlc.ListAttachmentsParams{BusinessID: tenancy.From(r.Context()).ID, Entity: r.URL.Query().Get("entity"), EntityID: &id})
	if err != nil {
		return err
	}
	httpjson.OK(w, rows)
	return nil
}

func (h *handlers) download(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	att, err := sqlc.New(h.d.Pool).GetAttachment(r.Context(), sqlc.GetAttachmentParams{BusinessID: tenancy.From(r.Context()).ID, ID: id})
	if err != nil {
		return httpjson.ErrNotFound
	}
	if err := tenancy.Check(r.Context(), attachmentModule(att.Entity), tenancy.View); err != nil {
		return err
	}
	if err := app.CheckFile(r.Context(), h.d.Pool, app.FileView, app.File{Entity: att.Entity, EntityID: att.EntityID, UploadedBy: att.UploadedBy}); err != nil {
		return err
	}
	if h.d.Files == nil {
		return httpjson.ErrNotFound
	}
	url, err := h.d.Files.PresignGet(r.Context(), att.ObjectKey, att.FileName, 10*time.Minute)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]string{"url": url})
	return nil
}

func (h *handlers) deleteAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	b := tenancy.From(r.Context())
	var att sqlc.Attachment
	err = dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		att, err = q.DeleteAttachment(r.Context(), sqlc.DeleteAttachmentParams{BusinessID: b.ID, ID: id})
		if err != nil {
			return httpjson.ErrNotFound
		}
		if err := checkDetach(b, att); err != nil {
			return err // rolls the delete back
		}
		if err := app.CheckFile(r.Context(), tx, app.FileRemove, app.File{Entity: att.Entity, EntityID: att.EntityID, UploadedBy: att.UploadedBy}); err != nil {
			return err
		}
		_, err = q.AddStorageUsed(r.Context(), sqlc.AddStorageUsedParams{ID: b.ID, StorageUsedBytes: -att.SizeBytes})
		return err
	})
	if err != nil {
		return err
	}
	if h.d.Files != nil {
		_ = h.d.Files.Delete(r.Context(), att.ObjectKey)
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *handlers) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid, _ := auth.UserIDFromContext(r.Context())
		u, err := sqlc.New(h.d.Pool).GetUser(r.Context(), uid)
		if err != nil || !h.d.Cfg.IsAdmin(u.Email) {
			httpjson.Fail(w, httpjson.ErrNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// adminList shows every business with its lead answers and usage (storage,
// customer emails today and this month, members, agents, last activity), so
// Kugie can spot Orbit and custom-build leads and plan abuse.
func (h *handlers) adminList(w http.ResponseWriter, r *http.Request) error {
	now := time.Now()
	sod := plans.StartOfDay(now)
	monthStart := time.Date(sod.Year(), sod.Month(), 1, 0, 0, 0, 0, plans.Location)
	rows, err := h.d.Pool.Query(r.Context(), `
		SELECT b.id::text AS id, b.name, b.sells, b.team_size, b.revenue_band, b.plan, b.plan_until, b.created_at,
		       (b.plan = 'pro' AND (b.plan_until IS NULL OR b.plan_until >= (now() AT TIME ZONE 'Asia/Jakarta')::date)) AS pro_active,
		       b.custom_domain, b.sender_email, b.sender_domain_verified,
		       u.email::text AS owner_email,
		       b.storage_used_bytes,
		       (SELECT count(*) FROM memberships m WHERE m.business_id = b.id) AS members,
		       (SELECT count(*) FROM journal_entries e WHERE e.business_id = b.id) AS entries,
		       (SELECT count(*) FROM email_log l WHERE l.business_id = b.id AND l.created_at >= $1) AS emails_today,
		       (SELECT count(*) FROM email_log l WHERE l.business_id = b.id AND l.created_at >= $2) AS emails_this_month,
		       (SELECT count(*) FROM mcp_connections c WHERE c.business_id = b.id AND c.revoked_at IS NULL) AS agents,
		       GREATEST(
		         (SELECT max(e.created_at) FROM journal_entries e WHERE e.business_id = b.id),
		         (SELECT max(a.created_at) FROM audit_log a WHERE a.business_id = b.id),
		         (SELECT max(l.created_at) FROM email_log l WHERE l.business_id = b.id),
		         (SELECT max(c.last_used_at) FROM mcp_connections c WHERE c.business_id = b.id)
		       ) AS last_activity
		FROM businesses b LEFT JOIN users u ON u.id = b.created_by
		ORDER BY b.created_at DESC LIMIT 500`, plans.StartOfDay(now), monthStart)
	if err != nil {
		return err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) adminSetPlan(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req struct {
		Plan  string     `json:"plan"`
		Until *time.Time `json:"until"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	if req.Plan != "free" && req.Plan != "pro" {
		return httpjson.Invalid(map[string]string{"plan": "free_or_pro"})
	}
	b, err := sqlc.New(h.d.Pool).SetPlan(r.Context(), sqlc.SetPlanParams{ID: id, Plan: req.Plan, PlanUntil: req.Until})
	if err != nil {
		return httpjson.ErrNotFound
	}
	h.d.Log.Info("plan changed by admin", "business_id", id, "plan", req.Plan)
	httpjson.OK(w, b)
	return nil
}

// adminSetSenderDomain records that the business's sender_email domain is
// (or is no longer) verified with the mail provider. Only then do Pro
// customer emails go out From that address.
func (h *handlers) adminSetSenderDomain(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	var req struct {
		Verified bool `json:"verified"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	b, err := sqlc.New(h.d.Pool).SetSenderDomainVerified(r.Context(), sqlc.SetSenderDomainVerifiedParams{ID: id, SenderDomainVerified: req.Verified})
	if err != nil {
		return httpjson.ErrNotFound
	}
	h.d.Log.Info("sender domain verification changed by admin", "business_id", id, "verified", req.Verified)
	httpjson.OK(w, b)
	return nil
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func localeOr(s string) string {
	if s == "en" {
		return "en"
	}
	return "id"
}

func safeName(n string) string {
	n = path.Base(strings.ReplaceAll(n, "\\", "/"))
	var b strings.Builder
	for _, r := range n {
		if r == '.' || r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}
