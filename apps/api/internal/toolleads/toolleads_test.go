package toolleads_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/storage"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
	"github.com/kugie-app/notulen/apps/api/internal/toolleads"
)

// fakeS3 is enough of S3 for the storage client: put, list, delete.
type fakeS3 struct {
	mu   sync.Mutex
	objs map[string]time.Time
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _ = io.Copy(io.Discard, r.Body)
	key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/bucket"), "/")
	switch {
	case r.Method == "PUT" && key != "":
		f.objs[key] = time.Now()
		w.Header().Set("ETag", `"x"`)
	case r.Method == "DELETE":
		delete(f.objs, key)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "GET" && key == "" && r.URL.Query().Get("list-type") == "2":
		type content struct {
			Key          string
			LastModified string
			Size         int
		}
		var out struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []content
		}
		for k, at := range f.objs {
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
				out.Contents = append(out.Contents, content{k, at.UTC().Format(time.RFC3339), 1})
			}
		}
		_ = xml.NewEncoder(w).Encode(out)
	case r.Method == "GET" && r.URL.Query().Has("location"):
		_, _ = io.WriteString(w, `<LocationConstraint></LocationConstraint>`)
	}
}

func (f *fakeS3) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for k := range f.objs {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

type env struct {
	*apitest.Client
	t  *testing.T
	s3 *fakeS3
}

// setup runs the API in development mode with storage and a job queue.
func setup(t *testing.T) *env {
	t.Helper()
	c := apitest.New(t)
	c.Deps.Cfg.Env, c.Deps.Cfg.TurnstileSecretKey = "development", ""
	c.Deps.Cfg.TurnstileHostnames, c.Deps.Cfg.SiteBaseURL = []string{"notulen.id"}, "https://notulen.id"
	s3 := &fakeS3{objs: map[string]time.Time{}}
	srv := httptest.NewServer(s3)
	t.Cleanup(srv.Close)
	files, err := storage.New(context.Background(), storage.Config{Endpoint: strings.TrimPrefix(srv.URL, "http://"), AccessKey: "a", SecretKey: "b", Bucket: "bucket", Region: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	c.Deps.Files = files
	if err := jobs.Migrate(context.Background(), c.Deps.Pool); err != nil {
		t.Fatal(err)
	}
	if c.Deps.Jobs, err = jobs.NewInserter(c.Deps.Pool, c.Deps.Log); err != nil {
		t.Fatal(err)
	}
	return &env{c, t, s3}
}

func address() string { return "lead-" + uuid.NewString() + "@example.test" }

func payload(email string, over map[string]any) map[string]any {
	p := map[string]any{"email": email, "company": "PT Maju", "tool": "invoice", "variant": "standar", "format": "pdf",
		"marketing": false, "consent_version": "2026-12", "turnstile_token": "tok"}
	for k, v := range over {
		p[k] = v
	}
	return p
}

var pdf = []byte("%PDF-1.7\nhello")

func workbook(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	parts := map[string]string{"[Content_Types].xml": "<Types/>", "xl/workbook.xml": "<workbook/>"}
	for k, v := range extra {
		if v == "" {
			delete(parts, k)
			continue
		}
		parts[k] = v
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, body)
	}
	_ = zw.Close()
	return buf.Bytes()
}

type answer struct {
	Status    int
	LeadToken string `json:"lead_token"`
	Emailed   bool   `json:"emailed"`
	Error     struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	} `json:"error"`
}

// create posts like the site's Worker does: no cookies, no CSRF token.
func (e *env) create(p map[string]any, files map[string][]byte) answer {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	b, _ := json.Marshal(p)
	_ = mw.WriteField("payload", string(b))
	for field, data := range files {
		w, _ := mw.CreateFormFile(field, "whatever-the-visitor-typed.exe")
		_, _ = w.Write(data)
	}
	_ = mw.Close()
	return e.post("/api/v1/public/tool-leads", mw.FormDataContentType(), &buf)
}

func (e *env) postJSON(path string, body any) answer {
	b, _ := json.Marshal(body)
	return e.post("/api/v1/public"+path, "application/json", bytes.NewReader(b))
}

func (e *env) post(path, contentType string, body io.Reader) answer {
	e.t.Helper()
	res, err := http.Post(e.URL()+path, contentType, body)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	a := answer{Status: res.StatusCode}
	_ = json.NewDecoder(res.Body).Decode(&a)
	return a
}

func (e *env) lead(email string) sqlc.ToolLead {
	e.t.Helper()
	var l sqlc.ToolLead
	err := e.Deps.Pool.QueryRow(context.Background(), `SELECT id, email::text, company, first_tool, marketing, marketing_version, marketing_at,
		unsubscribed_at, email_refused_at, converted_user_id, converted_at, created_at, last_contact_at FROM tool_leads WHERE email = $1`, email).
		Scan(&l.ID, &l.Email, &l.Company, &l.FirstTool, &l.Marketing, &l.MarketingVersion, &l.MarketingAt, &l.UnsubscribedAt, &l.EmailRefusedAt,
			&l.ConvertedUserID, &l.ConvertedAt, &l.CreatedAt, &l.LastContactAt)
	if err != nil {
		e.t.Fatalf("lead: %v", err)
	}
	return l
}

func (e *env) count(sql string, args ...any) (n int) {
	e.t.Helper()
	if err := e.Deps.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.Deps.Pool.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) emails(to string) []jobs.SendEmailArgs {
	e.t.Helper()
	rows, err := e.Deps.Pool.Query(context.Background(), `SELECT args FROM river_job WHERE kind = 'send_email' AND args->'message'->'To' ? $1 ORDER BY id`, to)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []jobs.SendEmailArgs
	for rows.Next() {
		var raw []byte
		var a jobs.SendEmailArgs
		if err := rows.Scan(&raw); err != nil {
			e.t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func TestCreateEmailsTheDocumentAndMergesByEmail(t *testing.T) {
	e := setup(t)
	to := address()
	a := e.create(payload("  "+strings.ToUpper(to)+" ", map[string]any{"company": "Rahasia\r\nCompany", "variant": "rahasia-variant"}),
		map[string][]byte{"pdf": pdf, "xlsx": workbook(t, nil)})
	if a.Status != 201 || !a.Emailed || a.LeadToken == "" {
		t.Fatalf("%+v", a)
	}
	l := e.lead(to)
	if l.Email != to || l.Company != "Rahasia Company" || l.FirstTool != "invoice" || l.Marketing {
		t.Fatalf("lead %+v", l)
	}
	mails := e.emails(to)
	if len(mails) != 1 {
		t.Fatalf("%d emails", len(mails))
	}
	m := mails[0]
	if m.ToolLeadID != l.ID.String() || m.EmailLogID != "" || len(m.AttachmentKeys) != 2 ||
		m.AttachmentKeys[0].FileName != "invoice.pdf" || m.AttachmentKeys[1].FileName != "invoice.xlsx" {
		t.Fatalf("job %+v", m)
	}
	for _, f := range m.AttachmentKeys {
		if !strings.HasPrefix(f.Key, "tool-files/") || !slices.Contains(e.s3.keys(), f.Key) {
			t.Fatalf("attachment %+v, stored %v", f, e.s3.keys())
		}
	}
	all := strings.ToLower(m.Message.Subject + m.Message.HTML + m.Message.Text)
	for _, typed := range []string{"rahasia", to, "whatever"} {
		if strings.Contains(all, strings.ToLower(typed)) {
			t.Errorf("email contains what the visitor typed: %q", typed)
		}
	}
	if !strings.Contains(m.Message.HTML, "https://notulen.id/berhenti-email?token="+toolleads.UnsubscribeToken(e.Deps.Cfg.SessionSecret, l.ID)) ||
		!strings.Contains(m.Message.HTML, "/sign-up") {
		t.Fatalf("links missing: %s", m.Message.HTML)
	}

	// A second tool, same address: one lead, first tool kept.
	b := e.create(payload(to, map[string]any{"tool": "rab", "company": "PT Baru", "format": "template"}), map[string][]byte{"xlsx": workbook(t, nil)})
	if b.Status != 201 || b.LeadToken != a.LeadToken {
		t.Fatalf("%+v", b)
	}
	if l := e.lead(to); l.FirstTool != "invoice" || l.Company != "PT Baru" {
		t.Fatalf("lead %+v", l)
	}
	if n := e.count(`SELECT count(*) FROM tool_lead_downloads WHERE lead_id = $1`, l.ID); n != 2 {
		t.Fatalf("%d downloads", n)
	}
	if m := e.emails(to); len(m) != 2 || m[1].AttachmentKeys[0].FileName != "template-rab.xlsx" {
		t.Fatalf("%+v", m)
	}
}

func TestNoFilesOrNoStorageStillRecordsTheLead(t *testing.T) {
	e := setup(t)
	to := address()
	if a := e.create(payload(to, nil), nil); a.Status != 201 || a.Emailed {
		t.Fatalf("%+v", a)
	}
	e.Deps.Files = nil
	if a := e.create(payload(to, nil), map[string][]byte{"pdf": pdf}); a.Status != 201 || a.Emailed {
		t.Fatalf("%+v", a)
	}
	if n := len(e.emails(to)); n != 0 {
		t.Fatalf("%d emails", n)
	}
}

func TestConsentRules(t *testing.T) {
	e := setup(t)
	to := address()
	e.create(payload(to, nil), nil)
	if l := e.lead(to); l.Marketing || l.MarketingAt != nil || l.MarketingVersion != "" {
		t.Fatalf("not ticked: %+v", l)
	}
	e.create(payload(to, map[string]any{"marketing": true, "consent_version": "v1"}), nil)
	ticked := e.lead(to)
	if !ticked.Marketing || ticked.MarketingAt == nil || ticked.MarketingVersion != "v1" {
		t.Fatalf("ticked: %+v", ticked)
	}
	e.create(payload(to, map[string]any{"consent_version": "v2"}), nil)
	if l := e.lead(to); !l.Marketing || l.MarketingVersion != "v1" || !l.MarketingAt.Equal(*ticked.MarketingAt) {
		t.Fatalf("a later visit without the tick changed consent: %+v", l)
	}
	tok := toolleads.UnsubscribeToken(e.Deps.Cfg.SessionSecret, ticked.ID)
	var first time.Time
	for i := range 2 {
		if a := e.postJSON("/tool-leads/unsubscribe", map[string]string{"token": tok}); a.Status != 204 {
			t.Fatalf("unsubscribe %d: %+v", i, a)
		}
		l := e.lead(to)
		if l.UnsubscribedAt == nil || (i == 1 && !l.UnsubscribedAt.Equal(first)) {
			t.Fatalf("unsubscribe %d: %+v", i, l)
		}
		first = *l.UnsubscribedAt
	}
	e.create(payload(to, nil), nil)
	if e.lead(to).UnsubscribedAt == nil {
		t.Fatal("a visit without the tick opted back in")
	}
	e.create(payload(to, map[string]any{"marketing": true, "consent_version": "v2"}), nil)
	if l := e.lead(to); l.UnsubscribedAt != nil || l.MarketingVersion != "v2" {
		t.Fatalf("ticking again did not opt back in: %+v", l)
	}
	if a := e.create(payload(address(), map[string]any{"marketing": true, "consent_version": ""}), nil); a.Status != 422 || a.Error.Fields["consent_version"] == "" {
		t.Fatalf("consent without a text version: %+v", a)
	}
}

func TestUnsubscribeIgnoresGET(t *testing.T) {
	e := setup(t)
	to := address()
	e.create(payload(to, nil), nil)
	res, err := http.Get(e.URL() + "/api/v1/public/tool-leads/unsubscribe?token=" + toolleads.UnsubscribeToken(e.Deps.Cfg.SessionSecret, e.lead(to).ID))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 405 || e.lead(to).UnsubscribedAt != nil {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestTurnstile(t *testing.T) {
	e := setup(t)
	reply := `{"success":true,"hostname":"notulen.id","action":"tool_lead"}`
	var asked int
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.FormValue("secret") != e.Deps.Cfg.TurnstileSecretKey || r.FormValue("response") != "tok" {
			t.Errorf("siteverify got %v", r.Form)
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(cf.Close)
	t.Cleanup(toolleads.SetVerifyURL(cf.URL))
	const testSecret = "1x0000000000000000000000000000000AA"

	for _, c := range []struct {
		name, env, secret, token, reply string
		status                          int
		code                            string
	}{
		{"accepted", "production", "s", "tok", reply, 201, ""},
		{"refused", "production", "s", "tok", `{"success":false,"error-codes":["timeout-or-duplicate"]}`, 403, "turnstile_failed"},
		{"missing token", "production", "s", "", reply, 403, "turnstile_failed"},
		{"wrong hostname", "production", "s", "tok", `{"success":true,"hostname":"evil.example","action":"tool_lead"}`, 403, "turnstile_failed"},
		{"no hostname", "production", "s", "tok", `{"success":true,"action":"tool_lead"}`, 403, "turnstile_failed"},
		{"wrong action", "production", "s", "tok", `{"success":true,"hostname":"notulen.id","action":"login"}`, 403, "turnstile_failed"},
		{"our secret is wrong", "production", "s", "tok", `{"success":false,"error-codes":["invalid-input-secret"]}`, 503, "tool_leads_unavailable"},
		{"cloudflare broken", "production", "s", "tok", `<html>`, 503, "tool_leads_unavailable"},
		{"not configured in production", "production", "", "tok", reply, 503, "tool_leads_unavailable"},
		{"not configured in staging", "staging", "", "tok", reply, 503, "tool_leads_unavailable"},
		{"test secret in production", "production", testSecret, "tok", `{"success":true,"hostname":"example.com","action":""}`, 503, "tool_leads_unavailable"},
		{"test secret in development", "development", testSecret, "tok", `{"success":true,"hostname":"example.com","action":""}`, 201, ""},
		{"real secret in development", "development", "s", "tok", `{"success":true,"hostname":"example.com","action":""}`, 403, "turnstile_failed"},
		{"no secret in development", "development", "", "", reply, 201, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.Deps.Cfg.Env, e.Deps.Cfg.TurnstileSecretKey, reply = c.env, c.secret, c.reply
			to := address()
			a := e.create(payload(to, map[string]any{"turnstile_token": c.token}), map[string][]byte{"pdf": pdf})
			if a.Status != c.status || a.Error.Code != c.code {
				t.Fatalf("%+v", a)
			}
			want := 0
			if c.status == 201 {
				want = 1
			}
			if n := e.count(`SELECT count(*) FROM tool_leads WHERE email = $1`, to); n != want || len(e.emails(to)) != want {
				t.Fatalf("%d leads, %d emails, want %d", n, len(e.emails(to)), want)
			}
		})
	}

	// A typo must not use up the visitor's token.
	e.Deps.Cfg.Env, e.Deps.Cfg.TurnstileSecretKey = "production", "s"
	before := asked
	if a := e.create(payload("nope", nil), nil); a.Status != 422 || asked != before {
		t.Fatalf("%+v, asked %d times", a, asked-before)
	}
}

func TestValidation(t *testing.T) {
	e := setup(t)
	big := append([]byte("%PDF-"), make([]byte, toolleads.MaxFile)...)
	full := append([]byte("%PDF-"), make([]byte, toolleads.MaxFile-5)...)
	for _, c := range []struct {
		name   string
		over   map[string]any
		files  map[string][]byte
		field  string
		reason string
	}{
		{"email", map[string]any{"email": "a@b"}, nil, "email", "invalid_email"},
		{"email with name", map[string]any{"email": "X <a@b.id>"}, nil, "email", "invalid_email"},
		{"two emails", map[string]any{"email": "a@b.id, c@d.id"}, nil, "email", "invalid_email"},
		{"no email", map[string]any{"email": " "}, nil, "email", "required"},
		{"no company", map[string]any{"company": " \n"}, nil, "company", "required"},
		{"long company", map[string]any{"company": strings.Repeat("é", 201)}, nil, "company", "too_long"},
		{"tool", map[string]any{"tool": "faktur"}, nil, "tool", "invalid"},
		{"format", map[string]any{"format": "docx"}, nil, "format", "invalid"},
		{"variant", map[string]any{"variant": "A B"}, nil, "variant", "invalid"},
		{"not a pdf", nil, map[string][]byte{"pdf": []byte("<html>")}, "pdf", "invalid_file"},
		{"empty pdf", nil, map[string][]byte{"pdf": {}}, "pdf", "invalid_file"},
		{"pdf as xlsx", nil, map[string][]byte{"xlsx": pdf}, "xlsx", "invalid_file"},
		{"zip without a workbook", nil, map[string][]byte{"xlsx": workbook(t, map[string]string{"xl/workbook.xml": ""})}, "xlsx", "invalid_file"},
		{"macros", nil, map[string][]byte{"xlsx": workbook(t, map[string]string{"xl/vbaProject.bin": "x"})}, "xlsx", "invalid_file"},
		{"renamed macros", nil, map[string][]byte{"xlsx": workbook(t, map[string]string{"[Content_Types].xml": `<Types><Override ContentType="application/vnd.ms-excel.sheet.macroEnabled.main+xml"/></Types>`})}, "xlsx", "invalid_file"},
		{"pdf too large", nil, map[string][]byte{"pdf": big}, "pdf", "file_too_large"},
		{"xlsx too large", nil, map[string][]byte{"xlsx": make([]byte, 6<<20)}, "xlsx", "file_too_large"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := e.create(payload(address(), c.over), c.files)
			if a.Status != 422 || a.Error.Code != "invalid" || a.Error.Fields[c.field] != c.reason || len(a.Error.Fields) != 1 {
				t.Fatalf("%+v", a)
			}
		})
	}
	if a := e.create(payload(address(), map[string]any{"variant": ""}), map[string][]byte{"pdf": full}); a.Status != 201 || !a.Emailed {
		t.Fatalf("exactly 2 MB, no variant: %+v", a)
	}
	if a := e.create(payload(address(), nil), map[string][]byte{"docx": pdf}); a.Status != 400 {
		t.Fatalf("unknown file: %+v", a)
	}
}

func TestFourthEmailInADayIsNotSent(t *testing.T) {
	e := setup(t)
	to := address()
	files := map[string][]byte{"pdf": pdf}
	// At once, so the limit has to hold under concurrency.
	var wg sync.WaitGroup
	var mu sync.Mutex
	emailed := 0
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := e.create(payload(to, nil), files)
			mu.Lock()
			defer mu.Unlock()
			if a.Status != 201 || a.LeadToken == "" {
				t.Errorf("%+v", a)
			}
			if a.Emailed {
				emailed++
			}
		}()
	}
	wg.Wait()
	if emailed != 3 || len(e.emails(to)) != 3 {
		t.Fatalf("%d answers said emailed, %d queued, want 3", emailed, len(e.emails(to)))
	}
	if n := e.count(`SELECT count(*) FROM tool_lead_downloads d JOIN tool_leads l ON l.id = d.lead_id WHERE l.email = $1`, to); n != 6 {
		t.Fatalf("%d downloads, want 6", n)
	}
	if k := e.s3.keys(); len(k) != 3 {
		t.Fatalf("documents that won't be emailed were kept: %v", k)
	}
	e.exec(`UPDATE tool_lead_downloads SET created_at = created_at - interval '25 hours' WHERE lead_id = $1`, e.lead(to).ID)
	if a := e.create(payload(to, nil), files); !a.Emailed {
		t.Fatalf("the next day: %+v", a)
	}
}

func TestLaterDownloadAndTokenPurposes(t *testing.T) {
	e := setup(t)
	to := address()
	tok := e.create(payload(to, nil), nil).LeadToken
	l := e.lead(to)
	unsub := toolleads.UnsubscribeToken(e.Deps.Cfg.SessionSecret, l.ID)
	e.exec(`UPDATE tool_leads SET last_contact_at = now() - interval '30 days' WHERE id = $1`, l.ID)
	body := func(token string) map[string]string {
		return map[string]string{"lead_token": token, "tool": "kwitansi", "variant": "", "format": "xlsx"}
	}
	if a := e.postJSON("/tool-leads/downloads", body(tok)); a.Status != 204 {
		t.Fatalf("%+v", a)
	}
	if n := e.count(`SELECT count(*) FROM tool_lead_downloads WHERE lead_id = $1 AND tool = 'kwitansi' AND format = 'xlsx' AND NOT emailed`, l.ID); n != 1 {
		t.Fatalf("%d downloads", n)
	}
	if time.Since(e.lead(to).LastContactAt) > time.Minute {
		t.Fatal("last contact not updated")
	}
	for name, bad := range map[string]string{"unsubscribe token": unsub, "empty": "", "junk": "abc", "lead id": l.ID.String(),
		"changed": "A" + tok[1:], "other secret": toolleads.UnsubscribeToken("other", l.ID)} {
		if a := e.postJSON("/tool-leads/downloads", body(bad)); a.Status != 404 {
			t.Errorf("download with %s: %+v", name, a)
		}
	}
	for name, bad := range map[string]string{"lead token": tok, "empty": "", "other secret": toolleads.UnsubscribeToken("other", l.ID)} {
		if a := e.postJSON("/tool-leads/unsubscribe", map[string]string{"token": bad}); a.Status != 404 {
			t.Errorf("unsubscribe with %s: %+v", name, a)
		}
	}
	if e.lead(to).UnsubscribedAt != nil {
		t.Fatal("unsubscribed by a wrong token")
	}
	if a := e.postJSON("/tool-leads/downloads", map[string]string{"lead_token": tok, "tool": "x", "format": "pdf"}); a.Status != 422 {
		t.Fatalf("%+v", a)
	}
	e.exec(`DELETE FROM tool_leads WHERE id = $1`, l.ID)
	if a := e.postJSON("/tool-leads/downloads", body(tok)); a.Status != 404 {
		t.Fatalf("deleted lead: %+v", a)
	}
	if a := e.postJSON("/tool-leads/unsubscribe", map[string]string{"token": unsub}); a.Status != 204 {
		t.Fatalf("deleted lead: %+v", a)
	}
}

func TestSignUpConvertsTheLead(t *testing.T) {
	e := setup(t)
	to := address()
	e.create(payload(to, nil), nil)
	var su struct {
		User struct {
			ID uuid.UUID `json:"id"`
		} `json:"user"`
	}
	// apitest.New already signed up someone who was never a lead.
	e.Do("POST", "/api/v1/auth/sign-up", map[string]any{"email": strings.ToUpper(to), "password": "supersecret123", "name": "Sari",
		"business": map[string]string{"name": "PT Maju", "sells": "goods", "team_size": "2-10", "revenue_band": "<500jt"}}, &su)
	l := e.lead(to)
	if l.ConvertedAt == nil || l.ConvertedUserID == nil || *l.ConvertedUserID != su.User.ID {
		t.Fatalf("%+v", l)
	}
}

func TestRefusedAddressIsMarked(t *testing.T) {
	e := setup(t)
	to := address()
	e.create(payload(to, nil), nil)
	r := toolleads.Refusals{Pool: e.Deps.Pool}
	for _, id := range []string{e.lead(to).ID.String(), uuid.NewString(), "junk"} {
		if err := r.EmailRefused(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	if e.lead(to).EmailRefusedAt == nil {
		t.Fatal("not marked")
	}
}

func TestFilesAreDeletedAfterAWeek(t *testing.T) {
	e := setup(t)
	now := time.Now()
	old, fresh := now.Add(-7*24*time.Hour-time.Minute), now.Add(-7*24*time.Hour+time.Minute)
	e.s3.objs = map[string]time.Time{
		"tool-files/a/invoice.pdf": old, "tool-files/b/invoice.pdf": fresh,
		"tool-files-other/x": old, "businesses/1/attachments/x.pdf": old, "platform-backups/2026/01/01/x.dump": old,
	}
	for i, want := range []int{1, 0} {
		if n, err := toolleads.PurgeFiles(context.Background(), e.Deps.Files, now); err != nil || n != want {
			t.Fatalf("run %d: %d, %v", i, n, err)
		}
	}
	if k := e.s3.keys(); len(k) != 4 || slices.Contains(k, "tool-files/a/invoice.pdf") {
		t.Fatalf("left: %v", k)
	}
}

type badStore struct{ deleted []string }

func (*badStore) List(context.Context, string) ([]storage.Object, error) {
	return []storage.Object{{Key: "attachments/x"}, {Key: "attachments/y", LastModified: time.Unix(1, 0)}, {Key: "tool-files/undated"}}, nil
}

func (s *badStore) Delete(_ context.Context, key string) error {
	s.deleted = append(s.deleted, key)
	return errors.New("should not be called")
}

func TestPurgeNeverLeavesItsPrefix(t *testing.T) {
	s := &badStore{}
	if n, err := toolleads.PurgeFiles(context.Background(), s, time.Now()); err != nil || n != 0 || len(s.deleted) != 0 {
		t.Fatalf("%d %v %v", n, err, s.deleted)
	}
}

func TestLeadsAreDeletedAfterAYear(t *testing.T) {
	e := setup(t)
	gone, kept := address(), address()
	for _, to := range []string{gone, kept} {
		e.create(payload(to, nil), nil)
	}
	id := e.lead(gone).ID
	e.exec(`UPDATE tool_leads SET last_contact_at = now() - interval '12 months 1 day' WHERE email = $1`, gone)
	e.exec(`UPDATE tool_leads SET created_at = now() - interval '3 years', last_contact_at = now() - interval '11 months 28 days' WHERE email = $1`, kept)
	for range 2 {
		if _, err := toolleads.PurgeLeads(context.Background(), e.Deps.Pool, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.count(`SELECT count(*) FROM tool_leads WHERE email = ANY($1)`, []string{gone, kept}); n != 1 {
		t.Fatalf("%d leads left, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM tool_lead_downloads WHERE lead_id = $1`, id); n != 0 {
		t.Fatalf("%d downloads left", n)
	}
	e.lead(kept)
}

func (e *env) makeAdmin() {
	var email string
	if err := e.Deps.Pool.QueryRow(context.Background(), `SELECT u.email::text FROM users u JOIN businesses b ON b.created_by = u.id WHERE b.id = $1`, e.BusinessID).Scan(&email); err != nil {
		e.t.Fatal(err)
	}
	e.Deps.Cfg.AdminEmails = []string{email}
}

func TestAdminRoutes(t *testing.T) {
	e := setup(t)
	tag := uuid.NewString()[:8]
	plain, opted, left, converted := address(), address(), address(), address()
	e.create(payload(plain, map[string]any{"company": `=HYPERLINK("http://evil.example") ` + tag}), nil)
	e.create(payload(opted, map[string]any{"company": "PT 100% " + tag, "marketing": true, "tool": "rab"}), nil)
	e.create(payload(left, map[string]any{"company": "PT Pergi " + tag, "marketing": true}), nil)
	e.postJSON("/tool-leads/unsubscribe", map[string]string{"token": toolleads.UnsubscribeToken(e.Deps.Cfg.SessionSecret, e.lead(left).ID)})
	e.create(payload(converted, map[string]any{"company": "PT Jadi " + tag}), nil)
	e.exec(`UPDATE tool_leads SET converted_at = now() WHERE email = $1`, converted)
	lead := "/api/v1/admin/tool-leads/" + e.lead(plain).ID.String()

	// Nobody but a Kugie admin, not even a business owner.
	for method, path := range map[string]string{"GET": "/api/v1/admin/tool-leads", "DELETE": lead} {
		if st, _ := e.Raw(method, path, nil); st != 404 {
			t.Fatalf("%s as an owner: %d", method, st)
		}
	}
	if st, _ := e.Raw("GET", "/api/v1/admin/tool-leads/export", nil); st != 404 {
		t.Fatalf("export as an owner: %d", st)
	}
	if res, err := http.Get(e.URL() + "/api/v1/admin/tool-leads"); err != nil || res.StatusCode != 401 {
		t.Fatalf("signed out: %v %v", res, err)
	}

	e.makeAdmin()
	for query, want := range map[string][]string{
		"":                {plain, opted, left, converted},
		"tool=rab":        {opted},
		"subscribed=true": {opted},
		"converted=true":  {converted},
		"converted=false": {plain, opted, left},
		"tool=slip_gaji":  {},
	} {
		var out struct {
			Leads []struct {
				Email string `json:"email"`
			} `json:"leads"`
			Total int `json:"total"`
		}
		e.Do("GET", "/api/v1/admin/tool-leads?q="+strings.ToUpper(tag)+"&"+query, nil, &out)
		got := []string{}
		for _, l := range out.Leads {
			got = append(got, l.Email)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) || out.Total != len(want) {
			t.Errorf("%q: %v (total %d), want %v", query, got, out.Total, want)
		}
		// The export has the same rows.
		st, body := e.Raw("GET", "/api/v1/admin/tool-leads/export?q="+tag+"&"+query, nil)
		recs, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\uFEFF")))).ReadAll()
		if st != 200 || err != nil || len(recs) != len(want)+1 {
			t.Fatalf("export %q: %d, %d rows, %v", query, st, len(recs), err)
		}
		for _, r := range recs {
			if strings.HasPrefix(r[1], "=") {
				t.Errorf("formula in the export: %q", r[1])
			}
		}
	}
	if st, _ := e.Raw("GET", "/api/v1/admin/tool-leads?tool=x", nil); st != 422 {
		t.Fatalf("unknown tool: %d", st)
	}
	e.Do("DELETE", lead, nil, nil)
	if st, _ := e.Raw("DELETE", lead, nil); st != 404 {
		t.Fatalf("second delete: %d", st)
	}
	if n := e.count(`SELECT count(*) FROM tool_leads WHERE email = ANY($1)`, []string{plain, opted}); n != 1 {
		t.Fatalf("%d leads left", n)
	}
}

func TestCSVText(t *testing.T) {
	for in, want := range map[string]string{
		"PT Maju": "PT Maju", "": "", "A-B": "A-B",
		"=1+1": "'=1+1", "+62": "'+62", "-2": "'-2", "@SUM(A1)": "'@SUM(A1)", " \t=1": "' \t=1", "＝1": "'＝1",
		"PT;=1+1": "PT,=1+1",
	} {
		if got := toolleads.CSVText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestProductionConfig(t *testing.T) {
	for k, v := range map[string]string{"ENV": "production", "APP_BASE_URL": "https://app.example.com", "API_BASE_URL": "https://api.example.com",
		"SESSION_SECRET": strings.Repeat("s", 32)} {
		t.Setenv(k, v)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SiteBaseURL != "https://notulen.id" || fmt.Sprint(cfg.TurnstileHostnames) != "[notulen.id]" {
		t.Fatalf("defaults: %q %v", cfg.SiteBaseURL, cfg.TurnstileHostnames)
	}
	t.Setenv("SITE_BASE_URL", "http://notulen.id")
	if _, err := config.Load(); err == nil {
		t.Fatal("an http site was accepted")
	}
}
