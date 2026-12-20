// Package mcp serves Notulen's MCP server and its OAuth 2.1 authorization
// server (PRO-2006).
//
//   - /mcp: streamable HTTP MCP, bearer token required. Tools come from the
//     app.RegisterMCPTool registry; each call runs as the token's user inside
//     its one business, with that user's permissions, and is audited as
//     actor_type 'agent'. Write tools need Notulen Pro.
//   - /oauth/register (RFC 7591), /oauth/authorize (consent screen, PKCE S256
//     only), /oauth/token (code and rotating refresh tokens), /oauth/revoke.
//   - /.well-known/oauth-authorization-server (RFC 8414) and
//     /.well-known/oauth-protected-resource[/mcp] (RFC 9728).
//   - Business routes: GET/DELETE /agents, and personal service tokens
//     (GET/POST/DELETE /service-tokens) for clients that can't do OAuth.
//
// All tokens are stored as sha256 hashes.
package mcp

import (
	"context"
	"net/http"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "mcp", Mount: Mount, User: MountConsent})
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "get_business",
		Description: "The business this connection works in: name, tax identity (NPWP, PKP), address and contact details, whether it has a logo, plan and its limits, lock date, fiscal year, and your role and permissions. Change the profile with update_business and the logo with set_business_logo."},
		getBusiness))
}

// Handlers returns the /mcp handler and the OAuth handler.
func Handlers(d *app.Deps, sessions *auth.SessionManager) (http.Handler, http.Handler) {
	o := &OAuth{d: d, sessions: sessions}
	return o.mcpHandler(), o
}

type noInput struct{}

func getBusiness(ctx context.Context, d *app.Deps, _ noInput) (map[string]any, error) {
	b := tenancy.From(ctx)
	biz, err := sqlc.New(d.Pool).GetBusiness(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	var lock, pkpSince, planUntil *string
	if biz.PlanUntil != nil {
		s := biz.PlanUntil.Format(time.DateOnly)
		planUntil = &s
	}
	if biz.LockDate != nil {
		s := biz.LockDate.Format(time.DateOnly)
		lock = &s
	}
	if biz.PkpSince != nil {
		s := biz.PkpSince.Format(time.DateOnly)
		pkpSince = &s
	}
	return map[string]any{
		"id": biz.ID, "name": biz.Name, "legal_name": biz.LegalName, "npwp": biz.Npwp, "nitku": biz.Nitku,
		"is_pkp": biz.IsPkp, "pkp_since": pkpSince, "address": biz.Address, "city": biz.City,
		"phone": biz.Phone, "email": biz.Email, "has_logo": biz.LogoKey != "",
		"base_currency": biz.BaseCurrency, "fiscal_year_start_month": biz.FiscalYearStart, "lock_date": lock,
		"locale": biz.Locale, "limits": plans.For(d.Cfg, b), "plan_until": planUntil,
		"you": map[string]any{"name": b.UserName, "role": b.Role, "permissions": b.Grants, "agent": b.Agent},
	}, nil
}
