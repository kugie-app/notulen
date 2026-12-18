// Package mcp serves Notulen's MCP server and its OAuth 2.1 authorization
// server (PRO-2006). Filled in by the MCP milestone.
package mcp

import (
	"net/http"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
)

// Handlers returns the /mcp handler and the OAuth handler. Nil means not mounted.
func Handlers(d *app.Deps, sessions *auth.SessionManager) (http.Handler, http.Handler) {
	return nil, nil
}
