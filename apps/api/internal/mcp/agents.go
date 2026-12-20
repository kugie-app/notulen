package mcp

import (
	"net/http"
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
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Mount adds the settings routes for connected agents and service tokens.
// Every member manages their own connections; owners and admins (users:edit)
// see and revoke everyone's.
func Mount(r chi.Router, d *app.Deps) {
	h := &agents{d}
	r.Method("GET", "/agents", httpjson.Handler(h.list))
	r.Method("DELETE", "/agents/{id}", httpjson.Handler(h.revoke))
	r.Method("GET", "/service-tokens", httpjson.Handler(h.listTokens))
	r.Method("POST", "/service-tokens", httpjson.Handler(h.createToken))
	r.Method("DELETE", "/service-tokens/{id}", httpjson.Handler(h.revoke))
}

type agents struct{ d *app.Deps }

// Agent is a connected agent as the settings page shows it.
type Agent struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"` // oauth | service
	Name       string     `json:"name"`
	ClientID   *string    `json:"client_id,omitempty"`
	TokenHint  string     `json:"token_hint,omitempty"`
	UserID     uuid.UUID  `json:"user_id"`
	UserName   string     `json:"user_name"`
	UserEmail  string     `json:"user_email"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	// Brand is claude, chatgpt, grok, n8n or empty (see clientBrand).
	Brand string `json:"brand"`
	// Permissions ticked when the agent was connected; null means all.
	Permissions []string `json:"permissions"`
}

func (h *agents) query(r *http.Request, kind string, mineOnly bool) ([]Agent, error) {
	b := tenancy.From(r.Context())
	p := sqlc.ListMCPConnectionsParams{BusinessID: b.ID}
	if mineOnly || !b.Can(tenancy.ModUsers, tenancy.Edit) {
		p.UserID = &b.UserID
	}
	if kind != "" {
		p.Kind = &kind
	}
	rows, err := sqlc.New(h.d.Pool).ListMCPConnections(r.Context(), p)
	if err != nil {
		return nil, err
	}
	out := make([]Agent, 0, len(rows))
	for _, c := range rows {
		out = append(out, Agent{ID: c.ID, Kind: c.Kind, Name: c.Name, ClientID: c.ClientID, TokenHint: c.TokenHint,
			UserID: c.UserID, UserName: c.UserName, UserEmail: c.UserEmail, ExpiresAt: c.ExpiresAt, LastUsedAt: c.LastUsedAt, CreatedAt: c.CreatedAt,
			Brand: clientBrand(c.ClientRedirectUris), Permissions: c.Permissions})
	}
	return out, nil
}

func (h *agents) list(w http.ResponseWriter, r *http.Request) error {
	out, err := h.query(r, "", false)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *agents) listTokens(w http.ResponseWriter, r *http.Request) error {
	out, err := h.query(r, "service", true)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *agents) revoke(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	b := tenancy.From(r.Context())
	p := sqlc.RevokeMCPConnectionParams{ID: id, BusinessID: b.ID}
	if !b.Can(tenancy.ModUsers, tenancy.Edit) {
		p.UserID = &b.UserID
	}
	return dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		n, err := sqlc.New(tx).RevokeMCPConnection(r.Context(), p)
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{Action: "revoke", Entity: "mcp_connection", EntityID: id}); err != nil {
			return err
		}
		httpjson.OK(w, map[string]bool{"ok": true})
		return nil
	})
}

// ServiceToken is returned once, on creation.
type ServiceToken struct {
	Agent
	Token    string `json:"token"`
	Endpoint string `json:"endpoint"`
}

func (h *agents) createToken(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days"` // 0 = until revoked
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	req.Name = strings.TrimSpace(req.Name)
	if !safeName(req.Name) {
		return httpjson.Invalid(map[string]string{"name": "required"})
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		return httpjson.Invalid(map[string]string{"expires_in_days": "out_of_range"})
	}
	b := tenancy.From(r.Context())
	o := &OAuth{d: h.d}
	var exp *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	token, digest := newToken(prefixService)
	var out ServiceToken
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		var n int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM mcp_connections WHERE business_id = $1 AND user_id = $2 AND kind = 'service' AND revoked_at IS NULL`, b.ID, b.UserID).Scan(&n); err != nil {
			return err
		}
		if n >= 20 {
			return httpjson.Conflict("too_many_tokens", "revoke an unused token first (limit 20)")
		}
		c, err := q.InsertMCPConnection(r.Context(), sqlc.InsertMCPConnectionParams{
			BusinessID: b.ID, UserID: b.UserID, Kind: "service", Name: req.Name, TokenHint: token[len(token)-4:], ExpiresAt: exp,
		})
		if err != nil {
			return err
		}
		if err := q.InsertMCPToken(r.Context(), sqlc.InsertMCPTokenParams{ConnectionID: c.ID, TokenHash: digest, Kind: "service", Resource: o.Resource(), ExpiresAt: exp}); err != nil {
			return err
		}
		out = ServiceToken{Agent: Agent{ID: c.ID, Kind: c.Kind, Name: c.Name, TokenHint: c.TokenHint, UserID: b.UserID, UserName: b.UserName,
			ExpiresAt: c.ExpiresAt, CreatedAt: c.CreatedAt}, Token: token, Endpoint: o.Resource()}
		return audit.Record(r.Context(), tx, audit.Entry{Action: "create", Entity: "mcp_connection", EntityID: c.ID, Summary: "service token " + req.Name})
	})
	if err != nil {
		return err
	}
	httpjson.Created(w, out)
	return nil
}
