// Package apitest runs the full API router in-process for endpoint tests. Use
// it from external test packages (package foo_test) to avoid import cycles.
package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/httpx"
	_ "github.com/kugie-app/notulen/apps/api/internal/modules"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

// Client is a signed-in API client bound to one business.
type Client struct {
	t          testing.TB
	srv        *httptest.Server
	http       *http.Client
	csrf       string
	BusinessID uuid.UUID
	Deps       *app.Deps
}

// New starts the router, signs up a new user and business, and returns a client.
func New(t testing.TB) *Client { return NewWith(t, nil) }

// Wire builds the handlers cmd wires outside the module registry (MCP, OAuth).
type Wire func(d *app.Deps, sessions *auth.SessionManager) httpx.Extra

// NewWith is New with extra handlers. cfg.APIBaseURL is the test server URL.
func NewWith(t testing.TB, wire Wire) *Client {
	t.Helper()
	pool := testutil.DB(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DatabaseURL = testutil.DSN()
	d := &app.Deps{Pool: pool, Log: testutil.Logger(), Cfg: cfg}
	var handler http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	cfg.APIBaseURL = srv.URL
	sessions := auth.NewSessionManager(pool, false)
	extra := httpx.Extra{}
	if wire != nil {
		extra = wire(d, sessions)
	}
	handler = httpx.NewRouter(d, sessions, extra)
	jar, _ := cookiejar.New(nil)
	c := &Client{t: t, srv: srv, http: &http.Client{Jar: jar}, Deps: d}
	var tok struct {
		CSRFToken string `json:"csrf_token"`
	}
	c.Do("GET", "/api/v1/auth/csrf", nil, &tok)
	c.csrf = tok.CSRFToken
	var su struct {
		BusinessID uuid.UUID `json:"business_id"`
	}
	c.Do("POST", "/api/v1/auth/sign-up", map[string]any{
		"email": fmt.Sprintf("api-%s@example.test", uuid.NewString()), "password": "supersecret123", "name": "Tester",
		"business": map[string]string{"name": "Usaha Uji", "sells": "goods", "team_size": "2-10", "revenue_band": "<500jt"},
	}, &su)
	c.BusinessID = su.BusinessID
	return c
}

// Join signs up another user and adds them to c's business with role. It
// returns their client and user id.
func (c *Client) Join(role, name string) (*Client, uuid.UUID) {
	c.t.Helper()
	jar, _ := cookiejar.New(nil)
	n := &Client{t: c.t, srv: c.srv, http: &http.Client{Jar: jar}, BusinessID: c.BusinessID, Deps: c.Deps}
	var tok struct {
		CSRFToken string `json:"csrf_token"`
	}
	n.Do("GET", "/api/v1/auth/csrf", nil, &tok)
	n.csrf = tok.CSRFToken
	email := fmt.Sprintf("join-%s@example.test", uuid.NewString())
	n.Do("POST", "/api/v1/auth/sign-up", map[string]any{"email": email, "password": "supersecret123", "name": name,
		"business": map[string]string{"name": "Usaha Lain", "sells": "goods", "team_size": "2-10", "revenue_band": "<500jt"}}, nil)
	var id uuid.UUID
	if err := c.Deps.Pool.QueryRow(context.Background(), `INSERT INTO memberships (business_id, user_id, role)
		SELECT $1, id, $3 FROM users WHERE email = $2 RETURNING user_id`, c.BusinessID, email, role).Scan(&id); err != nil {
		c.t.Fatal(err)
	}
	return n, id
}

// Do sends a request and decodes the JSON response into out (if not nil).
// It fails the test on any status >= 400. Use Raw to inspect errors.
func (c *Client) Do(method, path string, body any, out any) {
	c.t.Helper()
	status, data := c.Raw(method, path, body)
	if status >= 400 {
		c.t.Fatalf("%s %s: %d %s", method, path, status, data)
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: decode: %v (%s)", method, path, err, data)
		}
	}
}

// Raw sends a request and returns status and body.
func (c *Client) Raw(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.srv.URL+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

// Upload sends a multipart/form-data POST with one file in field and the
// given form fields, and returns status and body.
func (c *Client) Upload(path, field, fileName string, data []byte, fields map[string]string) (int, []byte) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile(field, fileName)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, err := http.NewRequest("POST", c.srv.URL+path, &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// B prefixes path with the business route: B("/accounts").
func (c *Client) B(path string) string { return "/api/v1/businesses/" + c.BusinessID.String() + path }

// HTTP returns a copy of the signed-in HTTP client (same cookie jar) that
// does not follow redirects.
func (c *Client) HTTP() *http.Client {
	return &http.Client{Jar: c.http.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// URL is the test server base URL.
func (c *Client) URL() string { return c.srv.URL }
