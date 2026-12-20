package mcp

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// The consent screen lives in the web app. It reads a pending authorization
// request and answers it here, with the signed-in user's session and the
// usual CSRF header. Only the user the request was made for can see or
// answer it.

// MountConsent adds /oauth/requests/{id} under /api/v1 (session, no business).
func MountConsent(r chi.Router, d *app.Deps) {
	h := &consent{d}
	r.Method("GET", "/oauth/requests/{id}", httpjson.Handler(h.get))
	r.Method("POST", "/oauth/requests/{id}", httpjson.Handler(h.answer))
}

type consent struct{ d *app.Deps }

// ConsentRequest is what the consent screen shows.
type ConsentRequest struct {
	Client     ConsentClient     `json:"client"`
	UserEmail  string            `json:"user_email"`
	Businesses []ConsentBusiness `json:"businesses"`
}

// ConsentClient is the app asking for access. Brand (claude, chatgpt, grok,
// n8n or empty) is only set when every redirect URI is on that app's domain.
type ConsentClient struct {
	Name         string `json:"name"`
	Brand        string `json:"brand"`
	RedirectHost string `json:"redirect_host"`
}

// ConsentBusiness is a business the user can connect, with the permissions
// they can grant in it.
type ConsentBusiness struct {
	ID          uuid.UUID         `json:"id"`
	Name        string            `json:"name"`
	Role        string            `json:"role"`
	Pro         bool              `json:"pro"`
	Permissions []PermissionState `json:"permissions"`
}

var errRequestGone = httpjson.Conflict("request_expired", "this connection request was already answered or has expired; connect again from your AI app")

// pending loads the request if it belongs to the signed-in user and is still
// open.
func (h *consent) pending(r *http.Request, q *sqlc.Queries) (sqlc.GetOAuthRequestRow, uuid.UUID, error) {
	uid, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return sqlc.GetOAuthRequestRow{}, uid, httpjson.ErrNotFound
	}
	req, err := q.GetOAuthRequest(r.Context(), id)
	if err != nil || req.UserID == nil || *req.UserID != uid {
		return req, uid, httpjson.ErrNotFound
	}
	if req.Status != "pending" || time.Now().After(req.ExpiresAt) {
		return req, uid, errRequestGone
	}
	return req, uid, nil
}

func (h *consent) get(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	q := sqlc.New(h.d.Pool)
	req, uid, err := h.pending(r, q)
	if err != nil {
		return err
	}
	user, err := q.GetUser(ctx, uid)
	if err != nil {
		return err
	}
	mine, err := q.ListMyBusinesses(ctx, uid)
	if err != nil {
		return err
	}
	out := ConsentRequest{
		Client:     ConsentClient{Name: req.ClientName, Brand: clientBrand(req.ClientRedirectUris), RedirectHost: hostOf(req.RedirectUri)},
		UserEmail:  user.Email,
		Businesses: []ConsentBusiness{},
	}
	for _, mb := range mine {
		b, err := tenancy.Load(ctx, h.d.Pool, mb.ID, uid)
		if err != nil {
			continue
		}
		out.Businesses = append(out.Businesses, ConsentBusiness{ID: mb.ID, Name: mb.Name, Role: mb.Role, Pro: mb.Plan == "pro",
			Permissions: permissionsFor(h.d.Cfg, b)})
	}
	httpjson.OK(w, out)
	return nil
}

func (h *consent) answer(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Decision    string    `json:"decision"` // approve | deny
		BusinessID  uuid.UUID `json:"business_id"`
		Permissions []string  `json:"permissions"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	if in.Decision != "approve" && in.Decision != "deny" {
		return httpjson.Invalid(map[string]string{"decision": "approve_or_deny"})
	}
	ctx := r.Context()
	var location string
	err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		if _, err := q.LockOAuthRequest(ctx, uuidParam(r)); err != nil {
			return httpjson.ErrNotFound
		}
		req, uid, err := h.pending(r, q)
		if err != nil {
			return err
		}
		u, err := url.Parse(req.RedirectUri)
		if err != nil {
			return err
		}
		v := u.Query()
		if req.State != "" {
			v.Set("state", req.State)
		}
		v.Set("iss", issuer(h.d))
		if in.Decision == "deny" {
			if err := q.DenyOAuthRequest(ctx, req.ID); err != nil {
				return err
			}
			v.Set("error", "access_denied")
		} else {
			b, err := tenancy.Load(ctx, tx, in.BusinessID, uid)
			if err != nil {
				return httpjson.Invalid(map[string]string{"business_id": "choose_business"})
			}
			perms, err := chosen(in.Permissions, permissionsFor(h.d.Cfg, b))
			if err != nil {
				return err
			}
			conn, err := q.InsertMCPConnection(ctx, sqlc.InsertMCPConnectionParams{
				BusinessID: b.ID, UserID: uid, Kind: "oauth", ClientID: &req.ClientID, Name: req.ClientName, Permissions: perms,
			})
			if err != nil {
				return err
			}
			code, codeHash := newToken("")
			if err := q.AuthorizeOAuthRequest(ctx, sqlc.AuthorizeOAuthRequestParams{ID: req.ID, ConnectionID: &conn.ID, CodeHash: codeHash}); err != nil {
				return err
			}
			if err := audit.Record(tenancy.With(ctx, b), tx, audit.Entry{Action: "create", Entity: "mcp_connection", EntityID: conn.ID,
				Summary: "connected AI agent " + req.ClientName, Changes: map[string]any{"permissions": perms}}); err != nil {
				return err
			}
			v.Set("code", code)
		}
		u.RawQuery = v.Encode()
		location = u.String()
		return nil
	})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]string{"redirect": location})
	return nil
}

// chosen checks the ticked permissions against what the business offers and
// returns them in the screen's order.
func chosen(keys []string, offered []PermissionState) ([]string, error) {
	if len(keys) == 0 {
		return nil, httpjson.Invalid(map[string]string{"permissions": "choose_at_least_one"})
	}
	out := []string{}
	for _, p := range offered {
		if !slices.Contains(keys, p.Key) {
			continue
		}
		if !p.Available {
			return nil, httpjson.Invalid(map[string]string{"permissions": "not_available:" + p.Key})
		}
		out = append(out, p.Key)
	}
	for _, k := range keys {
		if !slices.ContainsFunc(offered, func(p PermissionState) bool { return p.Key == k }) {
			return nil, httpjson.Invalid(map[string]string{"permissions": "unknown:" + k})
		}
	}
	return out, nil
}

func uuidParam(r *http.Request) uuid.UUID {
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	return id
}

func issuer(d *app.Deps) string { return (&OAuth{d: d}).Issuer() }

func hostOf(v string) string {
	u, err := url.Parse(v)
	if err != nil {
		return ""
	}
	return u.Host
}
