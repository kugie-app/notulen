package mcp_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/httpx"
	"github.com/kugie-app/notulen/apps/api/internal/mcp"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func newClient(t *testing.T) *apitest.Client {
	return apitest.NewWith(t, func(d *app.Deps, s *auth.SessionManager) httpx.Extra {
		m, o := mcp.Handlers(d, s)
		return httpx.Extra{MCP: m, MCPOAuth: o}
	})
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, c *apitest.Client, token string) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "notulen-test", Version: "1"}, nil)
	s, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: c.URL() + "/mcp", HTTPClient: &http.Client{Transport: bearer{token}}}, nil)
	if err != nil {
		t.Fatalf("mcp connect: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func call(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (*sdk.CallToolResult, string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	text := ""
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text += tc.Text
		}
	}
	return res, text
}

func postForm(t *testing.T, hc *http.Client, u string, v url.Values) (int, map[string]any, *http.Response) {
	t.Helper()
	resp, err := hc.PostForm(u, v)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return resp.StatusCode, out, resp
}

func pkce() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(h[:])
}

// authorize runs register -> authorize -> consent (granting perms) -> token
// and returns the tokens.
func authorize(t *testing.T, c *apitest.Client, perms ...string) (clientID string, tokens map[string]any) {
	t.Helper()
	plain := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	const redirect = "http://127.0.0.1:4567/callback"
	resp, err := http.Post(c.URL()+"/oauth/register", "application/json",
		strings.NewReader(`{"client_name":"Claude","redirect_uris":["`+redirect+`"],"token_endpoint_auth_method":"none","grant_types":["authorization_code","refresh_token"],"response_types":["code"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&reg)
	resp.Body.Close()
	if resp.StatusCode != 201 || reg.ClientID == "" {
		t.Fatalf("register: %d", resp.StatusCode)
	}
	verifier, challenge := pkce()
	q := url.Values{"client_id": {reg.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {"xyz"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "resource": {c.URL() + "/mcp"}, "scope": {"books"}}
	authURL := c.URL() + "/oauth/authorize?" + q.Encode()

	// Not signed in: sent to the web app's sign-in with a way back.
	resp, err = plain.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); resp.StatusCode != 302 || !strings.Contains(loc, "/sign-in?next=") || !strings.Contains(loc, url.QueryEscape("/oauth/authorize?")) {
		t.Fatalf("anonymous authorize: %d %s", resp.StatusCode, loc)
	}
	// plain PKCE is refused.
	bad := url.Values{}
	for k, v := range q {
		bad[k] = v
	}
	bad.Set("code_challenge_method", "plain")
	resp, _ = plain.Get(c.URL() + "/oauth/authorize?" + bad.Encode())
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Location"), "error=invalid_request") {
		t.Fatalf("plain PKCE accepted: %s", resp.Header.Get("Location"))
	}

	// Signed in: sent to the consent screen in the web app.
	hc := c.HTTP()
	resp, err = hc.Get(authURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	consentURL, _ := url.Parse(resp.Header.Get("Location"))
	reqID := consentURL.Query().Get("request")
	if resp.StatusCode != 302 || consentURL.Path != "/oauth/consent" || reqID == "" {
		t.Fatalf("signed-in authorize: %d %s", resp.StatusCode, consentURL)
	}
	var cr mcp.ConsentRequest
	c.Do("GET", "/api/v1/oauth/requests/"+reqID, nil, &cr)
	if cr.Client.Name != "Claude" || cr.Client.Brand != "" || cr.Client.RedirectHost != "127.0.0.1:4567" || len(cr.Businesses) != 1 || cr.Businesses[0].Name != "Usaha Uji" {
		t.Fatalf("consent request: %+v", cr)
	}
	// Nothing ticked, unknown or (on Free) Pro-only permissions are refused.
	for _, bad := range [][]string{{}, {"nope"}, {"read_books", "write_books"}} {
		if cr.Businesses[0].Pro && len(bad) == 2 {
			continue
		}
		status, _ := c.Raw("POST", "/api/v1/oauth/requests/"+reqID, map[string]any{"decision": "approve", "business_id": c.BusinessID, "permissions": bad})
		if status != 422 && status != 400 {
			t.Fatalf("permissions %v accepted: %d", bad, status)
		}
	}
	var answer struct{ Redirect string }
	c.Do("POST", "/api/v1/oauth/requests/"+reqID, map[string]any{"decision": "approve", "business_id": c.BusinessID, "permissions": perms}, &answer)
	loc, _ := url.Parse(answer.Redirect)
	if loc.Query().Get("code") == "" || loc.Query().Get("state") != "xyz" || loc.Query().Get("iss") != c.URL() {
		t.Fatalf("consent: %s", answer.Redirect)
	}
	// Answered once only.
	if status, _ := c.Raw("POST", "/api/v1/oauth/requests/"+reqID, map[string]any{"decision": "deny"}); status != 409 {
		t.Fatalf("second answer: %d", status)
	}
	grant := url.Values{"grant_type": {"authorization_code"}, "code": {loc.Query().Get("code")}, "client_id": {reg.ClientID},
		"redirect_uri": {redirect}, "resource": {c.URL() + "/mcp"}}
	grant.Set("code_verifier", strings.Repeat("a", 43))
	if status, _, _ := postForm(t, plain, c.URL()+"/oauth/token", grant); status != 400 {
		t.Fatalf("wrong PKCE verifier accepted: %d", status)
	}
	grant.Set("code_verifier", verifier)
	status, tokens, _ := postForm(t, plain, c.URL()+"/oauth/token", grant)
	if status != 200 || tokens["access_token"] == nil || tokens["refresh_token"] == nil {
		t.Fatalf("token: %d %v", status, tokens)
	}
	if status, _, _ := postForm(t, plain, c.URL()+"/oauth/token", grant); status != 400 {
		t.Fatalf("code replay accepted: %d", status)
	}
	return reg.ClientID, tokens
}

// refused reports whether calling the tool failed: unknown to this
// connection, or an error result.
func refused(s *sdk.ClientSession, name string, args map[string]any) bool {
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	return err != nil || res.IsError
}

func TestOAuthFlowAndTools(t *testing.T) {
	c := newClient(t)

	// Discovery.
	var asMeta, prMeta map[string]any
	c.Do("GET", "/.well-known/oauth-authorization-server", nil, &asMeta)
	c.Do("GET", "/.well-known/oauth-protected-resource/mcp", nil, &prMeta)
	if asMeta["issuer"] != c.URL() || asMeta["registration_endpoint"] != c.URL()+"/oauth/register" || prMeta["resource"] != c.URL()+"/mcp" {
		t.Fatalf("metadata: %v %v", asMeta, prMeta)
	}
	resp, err := http.Post(c.URL()+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "oauth-protected-resource/mcp") {
		t.Fatalf("unauthenticated mcp: %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	clientID, tokens := authorize(t, c, "read_documents", "read_books")
	access := tokens["access_token"].(string)

	s := connect(t, c, access)
	list, err := s.ListTools(context.Background(), &sdk.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range list.Tools {
		names[tl.Name] = true
	}
	for _, n := range []string{"get_business", "list_accounts", "get_account_ledger", "list_journals", "get_journal", "trial_balance", "search", "list_invoices"} {
		if !names[n] {
			t.Fatalf("tool %s missing: %v", n, names)
		}
	}
	// Write permissions were not granted, so write tools are not offered.
	for _, n := range []string{"create_journal", "reverse_journal", "create_invoice", "record_payment"} {
		if names[n] {
			t.Fatalf("ungranted tool %s offered", n)
		}
	}
	res, text := call(t, s, "list_accounts", nil)
	if res.IsError || !strings.Contains(text, `"1-1001"`) {
		t.Fatalf("list_accounts: %s", text)
	}
	res, text = call(t, s, "get_business", nil)
	if res.IsError || !strings.Contains(text, "Usaha Uji") || !strings.Contains(text, `"plan":"free"`) {
		t.Fatalf("get_business: %s", text)
	}
	if res, text = call(t, s, "search", map[string]any{"query": "kas"}); res.IsError || !strings.Contains(text, "1-1001") {
		t.Fatalf("search: %s", text)
	}

	journal := map[string]any{"date": "2026-12-01", "memo": "modal dari agen", "lines": []map[string]any{
		{"account_code": "1-1001", "debit": "250000"}, {"account_code": "3-1000", "credit": "250000"}}}
	if !refused(s, "create_journal", journal) {
		t.Fatal("ungranted create_journal ran")
	}

	// Pro: the write goes through and is audited as the agent.
	if _, err := c.Deps.Pool.Exec(context.Background(), `UPDATE businesses SET plan = 'pro' WHERE id = $1`, c.BusinessID); err != nil {
		t.Fatal(err)
	}
	// Upgrading does not widen an existing connection.
	if !refused(s, "create_journal", journal) {
		t.Fatal("upgrade widened a read-only connection")
	}
	_, writer := authorize(t, c, "read_books", "write_books")
	s = connect(t, c, writer["access_token"].(string))
	res, text = call(t, s, "create_journal", journal)
	if res.IsError {
		t.Fatalf("pro create_journal: %s", text)
	}
	var created struct{ ID, Number string }
	_ = json.Unmarshal([]byte(text), &created)
	var actorType, actorName string
	if err := c.Deps.Pool.QueryRow(context.Background(), `SELECT actor_type, actor_name FROM audit_log WHERE business_id = $1 AND entity = 'journal' AND entity_id = $2`, c.BusinessID, created.ID).Scan(&actorType, &actorName); err != nil {
		t.Fatal(err)
	}
	if actorType != "agent" || !strings.HasPrefix(actorName, "Claude") {
		t.Fatalf("audit actor: %s %s", actorType, actorName)
	}
	if res, text = call(t, s, "trial_balance", map[string]any{"as_of": "2026-12-31"}); res.IsError || !strings.Contains(text, `"total_debit":"250000"`) {
		t.Fatalf("trial_balance: %s", text)
	}
	if res, text = call(t, s, "get_journal", map[string]any{"number": created.Number}); res.IsError || !strings.Contains(text, "modal dari agen") {
		t.Fatalf("get_journal: %s", text)
	}
	if res, text = call(t, s, "reverse_journal", map[string]any{"id": created.ID}); res.IsError {
		t.Fatalf("reverse_journal: %s", text)
	}
	if res, text = call(t, s, "create_journal", map[string]any{"date": "2026-12-01", "lines": []map[string]any{
		{"account_code": "1-1001", "debit": "1"}, {"account_code": "3-1000", "credit": "2"}}}); !res.IsError || !strings.Contains(text, "unbalanced") {
		t.Fatalf("unbalanced journal: %s", text)
	}

	// Back on Free, granted writes are refused with a clear message.
	if _, err := c.Deps.Pool.Exec(context.Background(), `UPDATE businesses SET plan = 'free' WHERE id = $1`, c.BusinessID); err != nil {
		t.Fatal(err)
	}
	if res, text = call(t, s, "create_journal", journal); !res.IsError || !strings.Contains(text, "MCP write tools need Notulen Pro") {
		t.Fatalf("free create_journal: %v %s", res.IsError, text)
	}

	// Connected agents list shows both OAuth connections with what they may do.
	var agents []struct {
		ID, Kind, Name string
		Permissions    []string
	}
	c.Do("GET", c.B("/agents"), nil, &agents)
	if len(agents) != 2 || agents[0].Kind != "oauth" || agents[0].Name != "Claude" || strings.Join(agents[0].Permissions, ",") != "read_books,write_books" ||
		strings.Join(agents[1].Permissions, ",") != "read_documents,read_books" {
		t.Fatalf("agents: %+v", agents)
	}

	// Refresh rotates: the new pair works, the old refresh token is dead, and
	// replaying it revokes the connection.
	plain := &http.Client{}
	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens["refresh_token"].(string)}, "client_id": {clientID}}
	status, rotated, _ := postForm(t, plain, c.URL()+"/oauth/token", refresh)
	if status != 200 || rotated["refresh_token"] == tokens["refresh_token"] {
		t.Fatalf("refresh: %d %v", status, rotated)
	}
	if _, text := call(t, connect(t, c, rotated["access_token"].(string)), "list_accounts", nil); !strings.Contains(text, "1-1001") {
		t.Fatalf("rotated access token: %s", text)
	}
	if status, body, _ := postForm(t, plain, c.URL()+"/oauth/token", refresh); status != 400 || body["error"] != "invalid_grant" {
		t.Fatalf("old refresh token accepted: %d %v", status, body)
	}
	next := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rotated["refresh_token"].(string)}, "client_id": {clientID}}
	if status, _, _ := postForm(t, plain, c.URL()+"/oauth/token", next); status != 400 {
		t.Fatalf("refresh after replay should be revoked: %d", status)
	}
	req, _ := http.NewRequest("POST", c.URL()+"/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+rotated["access_token"].(string))
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("access after replay: %d", resp.StatusCode)
	}
	c.Do("GET", c.B("/agents"), nil, &agents)
	if len(agents) != 1 || strings.Join(agents[0].Permissions, ",") != "read_books,write_books" {
		t.Fatalf("revoked connection still listed: %+v", agents)
	}
}

func TestServiceTokens(t *testing.T) {
	c := newClient(t)
	var st struct {
		ID, Token, Endpoint string
	}
	c.Do("POST", c.B("/service-tokens"), map[string]any{"name": "Grok bot"}, &st)
	if !strings.HasPrefix(st.Token, "ntl_st_") || st.Endpoint != c.URL()+"/mcp" {
		t.Fatalf("service token: %+v", st)
	}
	var stored int
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM mcp_tokens WHERE token_hash = sha256(convert_to($1, 'UTF8'))`, st.Token).Scan(&stored)
	if stored != 1 {
		t.Fatalf("token not stored hashed: %d", stored)
	}
	var list []struct{ ID, Kind string }
	c.Do("GET", c.B("/service-tokens"), nil, &list)
	if len(list) != 1 || list[0].Kind != "service" {
		t.Fatalf("list: %+v", list)
	}
	s := connect(t, c, st.Token)
	if res, text := call(t, s, "list_journals", nil); res.IsError {
		t.Fatalf("list_journals: %s", text)
	}
	c.Do("DELETE", c.B("/service-tokens/"+list[0].ID), nil, nil)
	req, _ := http.NewRequest("POST", c.URL()+"/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+st.Token)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("revoked service token: %d", resp.StatusCode)
	}
}

func TestRateLimitPerToken(t *testing.T) {
	old := mcp.RateLimit
	mcp.RateLimit.Requests = 3
	t.Cleanup(func() { mcp.RateLimit = old })
	c := newClient(t)
	var st struct{ Token string }
	c.Do("POST", c.B("/service-tokens"), map[string]any{"name": "loop"}, &st)
	codes := []int{}
	for range 4 {
		req, _ := http.NewRequest("POST", c.URL()+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+st.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		codes = append(codes, resp.StatusCode)
	}
	if codes[3] != 429 {
		t.Fatalf("rate limit: %v", codes)
	}
}
