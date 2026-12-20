package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Token lifetimes.
const (
	AccessTTL  = time.Hour
	RefreshTTL = 30 * 24 * time.Hour
	codeTTL    = 2 * time.Minute
)

// Scope is the single OAuth scope Notulen advertises. What an agent may do is
// decided by the approving user's role in the chosen business and the plan
// (writes need Pro), not by scopes.
const Scope = "books"

// Token prefixes make leaked Notulen tokens easy to recognise in scanners.
const (
	prefixAccess  = "ntl_at_"
	prefixRefresh = "ntl_rt_"
	prefixService = "ntl_st_"
)

// OAuth is the OAuth 2.1 authorization server for the MCP resource.
type OAuth struct {
	d        *app.Deps
	sessions *auth.SessionManager
}

// Issuer is the authorization server identifier: the API origin.
func (o *OAuth) Issuer() string { return strings.TrimRight(o.d.Cfg.APIBaseURL, "/") }

// Resource is the MCP endpoint URL tokens are bound to (RFC 8707).
func (o *OAuth) Resource() string { return o.Issuer() + "/mcp" }

func newToken(prefix string) (string, []byte) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("mcp: secure randomness unavailable")
	}
	s := prefix + base64.RawURLEncoding.EncodeToString(b)
	return s, hashToken(s)
}

func hashToken(v string) []byte { h := sha256.Sum256([]byte(v)); return h[:] }

func jsonReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	body := map[string]string{"error": code}
	if desc != "" {
		body["error_description"] = desc
	}
	jsonReply(w, status, body)
}

// ServeHTTP routes on the full path: the router mounts this handler at
// /oauth and at the .well-known metadata paths.
func (o *OAuth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch p := strings.TrimRight(r.URL.Path, "/"); {
	case r.Method == http.MethodGet && p == "/.well-known/oauth-authorization-server":
		o.metadata(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/.well-known/oauth-protected-resource"):
		o.resourceMetadata(w, r)
	case r.Method == http.MethodPost && p == "/oauth/register":
		o.register(w, r)
	case r.Method == http.MethodGet && p == "/oauth/authorize":
		o.authorize(w, r)
	case r.Method == http.MethodPost && p == "/oauth/token":
		o.token(w, r)
	case r.Method == http.MethodPost && p == "/oauth/revoke":
		o.revoke(w, r)
	default:
		http.NotFound(w, r)
	}
}

// RFC 8414.
func (o *OAuth) metadata(w http.ResponseWriter, _ *http.Request) {
	iss := o.Issuer()
	jsonReply(w, 200, map[string]any{
		"issuer":                                         iss,
		"authorization_endpoint":                         iss + "/oauth/authorize",
		"token_endpoint":                                 iss + "/oauth/token",
		"registration_endpoint":                          iss + "/oauth/register",
		"revocation_endpoint":                            iss + "/oauth/revoke",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"scopes_supported":                               []string{Scope},
		"authorization_response_iss_parameter_supported": true,
		"service_documentation":                          "https://notulen.id/docs/mcp",
	})
}

// RFC 9728.
func (o *OAuth) resourceMetadata(w http.ResponseWriter, _ *http.Request) {
	jsonReply(w, 200, map[string]any{
		"resource":                 o.Resource(),
		"authorization_servers":    []string{o.Issuer()},
		"scopes_supported":         []string{Scope},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Notulen",
	})
}

func validRedirect(v string) bool {
	u, err := url.Parse(v)
	if err != nil || len(v) > 2048 || u.Host == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "127.0.0.1" || h == "localhost" || h == "::1"
	}
	return false
}

func safeName(v string) bool {
	v = strings.TrimSpace(v)
	return v != "" && len(v) <= 100 && strings.IndexFunc(v, unicode.IsControl) < 0
}

// RFC 7591 dynamic client registration. Only public clients (PKCE, no secret).
func (o *OAuth) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string   `json:"client_name"`
		Redirects []string `json:"redirect_uris"`
		Method    string   `json:"token_endpoint_auth_method"`
		Grants    []string `json:"grant_types"`
		Responses []string `json:"response_types"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	if err := dec.Decode(&in); err != nil {
		oauthError(w, 400, "invalid_client_metadata", "body must be JSON")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "AI agent"
	}
	if !safeName(in.Name) || len(in.Redirects) == 0 || len(in.Redirects) > 10 || (in.Method != "" && in.Method != "none") {
		oauthError(w, 400, "invalid_client_metadata", "public clients only (token_endpoint_auth_method none), 1-10 redirect_uris")
		return
	}
	for _, u := range in.Redirects {
		if !validRedirect(u) {
			oauthError(w, 400, "invalid_redirect_uri", "redirect URIs must be https, or http on localhost")
			return
		}
	}
	for _, g := range in.Grants {
		if g != "authorization_code" && g != "refresh_token" {
			oauthError(w, 400, "invalid_client_metadata", "unsupported grant type "+g)
			return
		}
	}
	for _, rt := range in.Responses {
		if rt != "code" {
			oauthError(w, 400, "invalid_client_metadata", "unsupported response type "+rt)
			return
		}
	}
	id := "ntl_client_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	name := strings.TrimSpace(in.Name)
	if err := sqlc.New(o.d.Pool).InsertMCPClient(r.Context(), sqlc.InsertMCPClientParams{ID: id, Name: name, RedirectUris: in.Redirects}); err != nil {
		o.d.Log.Error("mcp register", "err", err)
		oauthError(w, 503, "temporarily_unavailable", "")
		return
	}
	jsonReply(w, 201, map[string]any{
		"client_id": id, "client_name": name, "redirect_uris": in.Redirects, "token_endpoint_auth_method": "none",
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"client_id_issued_at": time.Now().Unix(),
	})
}

var challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// authorize validates the request, then sends a signed-in user to the
// consent screen in the web app (app.notulen.id/oauth/consent), or sends them
// to sign in first. The screen reads and answers the request through
// /api/v1/oauth/requests/{id} (consent.go).
func (o *OAuth) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ctx := r.Context()
	client, err := sqlc.New(o.d.Pool).GetMCPClient(ctx, q.Get("client_id"))
	if err != nil || !slices.Contains(client.RedirectUris, q.Get("redirect_uri")) {
		o.toApp(w, r, url.Values{"error": {"invalid_client"}})
		return
	}
	redirectErr := func(code string) {
		u, _ := url.Parse(q.Get("redirect_uri"))
		v := u.Query()
		v.Set("error", code)
		if s := q.Get("state"); s != "" {
			v.Set("state", s)
		}
		v.Set("iss", o.Issuer())
		u.RawQuery = v.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound)
	}
	if q.Get("response_type") != "code" {
		redirectErr("unsupported_response_type")
		return
	}
	if q.Get("code_challenge_method") != "S256" || !challengeRe.MatchString(q.Get("code_challenge")) || len(q.Get("state")) > 1024 {
		redirectErr("invalid_request")
		return
	}
	if res := q.Get("resource"); res != "" && strings.TrimRight(res, "/") != o.Resource() {
		redirectErr("invalid_target")
		return
	}
	sess, ok := o.session(r)
	if !ok {
		next := o.Issuer() + r.URL.RequestURI()
		http.Redirect(w, r, strings.TrimRight(o.d.Cfg.AppBaseURL, "/")+"/sign-in?next="+url.QueryEscape(next), http.StatusFound)
		return
	}
	reqID, err := sqlc.New(o.d.Pool).InsertOAuthRequest(ctx, sqlc.InsertOAuthRequestParams{
		ClientID: client.ID, RedirectUri: q.Get("redirect_uri"), Resource: o.Resource(), State: q.Get("state"),
		Challenge: q.Get("code_challenge"), Scope: q.Get("scope"), UserID: &sess.UserID,
	})
	if err != nil {
		o.d.Log.Error("mcp oauth", "path", r.URL.Path, "err", err)
		o.toApp(w, r, url.Values{"error": {"server_error"}})
		return
	}
	o.toApp(w, r, url.Values{"request": {reqID.String()}})
}

// toApp sends the browser to the web app's consent screen.
func (o *OAuth) toApp(w http.ResponseWriter, r *http.Request, v url.Values) {
	http.Redirect(w, r, strings.TrimRight(o.d.Cfg.AppBaseURL, "/")+"/oauth/consent?"+v.Encode(), http.StatusFound)
}

func (o *OAuth) session(r *http.Request) (auth.Session, bool) {
	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil || c.Value == "" {
		return auth.Session{}, false
	}
	s, err := o.sessions.Lookup(r.Context(), c.Value)
	return s, err == nil
}

// token implements the authorization_code (PKCE S256) and refresh_token
// grants. Refresh tokens rotate; replaying a used one revokes the connection.
func (o *OAuth) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "form body required")
		return
	}
	f := r.PostForm
	if res := f.Get("resource"); res != "" && strings.TrimRight(res, "/") != o.Resource() {
		oauthError(w, 400, "invalid_target", "")
		return
	}
	clientID := f.Get("client_id")
	if clientID == "" {
		oauthError(w, 400, "invalid_request", "client_id required")
		return
	}
	ctx := r.Context()
	var out map[string]any
	var replay bool
	err := dbx.WithTx(ctx, o.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		var connID uuid.UUID
		switch f.Get("grant_type") {
		case "authorization_code":
			req, err := q.LockOAuthCode(ctx, hashToken(f.Get("code")))
			verifier := f.Get("code_verifier")
			computed := base64.RawURLEncoding.EncodeToString(sha256Bytes(verifier))
			if err != nil || req.UsedAt != nil || time.Now().After(req.ExpiresAt) || req.ClientID != clientID ||
				req.RedirectUri != f.Get("redirect_uri") || req.ConnectionID == nil || len(verifier) < 43 || len(verifier) > 128 ||
				subtle.ConstantTimeCompare([]byte(computed), []byte(req.Challenge)) != 1 {
				return errGrant
			}
			if err := q.UseOAuthCode(ctx, req.ID); err != nil {
				return err
			}
			connID = *req.ConnectionID
		case "refresh_token":
			tok, err := q.LockRefreshToken(ctx, hashToken(f.Get("refresh_token")))
			if err != nil || tok.Resource != o.Resource() || (tok.ExpiresAt != nil && time.Now().After(*tok.ExpiresAt)) {
				return errGrant
			}
			conn, err := q.GetLiveMCPConnection(ctx, tok.ConnectionID)
			if err != nil || conn.ClientID == nil || *conn.ClientID != clientID {
				return errGrant
			}
			if tok.UsedAt != nil {
				// Reuse of a rotated refresh token: assume theft, cut the connection.
				replay = true
				return q.RevokeMCPConnectionByID(ctx, conn.ID)
			}
			if err := q.UseMCPToken(ctx, tok.ID); err != nil {
				return err
			}
			connID = conn.ID
		default:
			return errUnsupportedGrant
		}
		conn, err := q.GetLiveMCPConnection(ctx, connID)
		if err != nil {
			return errGrant
		}
		// The user must still be a member of the business.
		if _, err := tenancy.Load(ctx, tx, conn.BusinessID, conn.UserID); err != nil {
			return errGrant
		}
		access, accessHash := newToken(prefixAccess)
		refresh, refreshHash := newToken(prefixRefresh)
		aexp, rexp := time.Now().Add(AccessTTL), time.Now().Add(RefreshTTL)
		if err := q.InsertMCPToken(ctx, sqlc.InsertMCPTokenParams{ConnectionID: conn.ID, TokenHash: accessHash, Kind: "access", Resource: o.Resource(), ExpiresAt: &aexp}); err != nil {
			return err
		}
		if err := q.InsertMCPToken(ctx, sqlc.InsertMCPTokenParams{ConnectionID: conn.ID, TokenHash: refreshHash, Kind: "refresh", Resource: o.Resource(), ExpiresAt: &rexp}); err != nil {
			return err
		}
		out = map[string]any{"access_token": access, "refresh_token": refresh, "token_type": "Bearer",
			"expires_in": int(AccessTTL.Seconds()), "scope": Scope}
		return nil
	})
	switch {
	case replay:
		oauthError(w, 400, "invalid_grant", "refresh token already used; the connection was revoked")
	case errors.Is(err, errGrant):
		oauthError(w, 400, "invalid_grant", "")
	case errors.Is(err, errUnsupportedGrant):
		oauthError(w, 400, "unsupported_grant_type", "")
	case err != nil:
		o.d.Log.Error("mcp token", "err", err)
		oauthError(w, 500, "server_error", "")
	default:
		jsonReply(w, 200, out)
	}
}

var (
	errGrant            = errors.New("invalid_grant")
	errUnsupportedGrant = errors.New("unsupported_grant_type")
)

func sha256Bytes(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

// revoke implements RFC 7009. Revoking any token of a connection revokes the
// connection, so the agent loses access entirely. Always 200.
func (o *OAuth) revoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "")
		return
	}
	ctx := r.Context()
	q := sqlc.New(o.d.Pool)
	conn, err := q.GetConnectionByTokenHash(ctx, hashToken(r.PostForm.Get("token")))
	if err == nil && (conn.Kind == "service" || (conn.ClientID != nil && *conn.ClientID == r.PostForm.Get("client_id"))) {
		if err := q.RevokeMCPConnectionByID(ctx, conn.ID); err != nil {
			oauthError(w, 503, "temporarily_unavailable", "")
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
}
