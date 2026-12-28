package toolleads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/httpx/middleware"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/turnstile"
)

const (
	// MaxEmailsPerDay is how many documents one address is emailed in 24
	// hours. Further downloads are recorded but not emailed.
	MaxEmailsPerDay = 3
	// turnstileAction is the action the site's widget is rendered with.
	turnstileAction = "tool_lead"
	maxCompany      = 200
	maxPayload      = 16 << 10
)

var (
	errUnavailable = httpjson.NewError(http.StatusServiceUnavailable, "tool_leads_unavailable", "the free tools are not available right now")
	errTurnstile   = httpjson.NewError(http.StatusForbidden, "turnstile_failed", "could not confirm you are human")

	slug = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	// consentVersion names the text next to the marketing checkbox.
	consentVersion = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)
)

func mountPublic(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	// The site's Worker limits each visitor. Its requests may all arrive from
	// a few addresses, so these limits only stop a flood.
	create := middleware.NewRateLimit(60, time.Minute, nil)
	other := middleware.NewRateLimit(300, time.Minute, nil)
	r.With(create.Middleware).Method("POST", "/tool-leads", httpjson.Handler(h.create))
	r.With(other.Middleware).Method("POST", "/tool-leads/downloads", httpjson.Handler(h.download))
	r.With(other.Middleware).Method("POST", "/tool-leads/unsubscribe", httpjson.Handler(h.unsubscribe))
}

// verifier returns how to check visitors, or false when the tools are off.
// Without a real Turnstile secret only development may run them.
func verifier(cfg *config.Config) (check func(ctx context.Context, token string) error, on bool) {
	test := turnstile.IsTestSecret(cfg.TurnstileSecretKey)
	if !cfg.IsDevelopment() && (cfg.TurnstileSecretKey == "" || test) {
		return nil, false
	}
	if cfg.TurnstileSecretKey == "" {
		return func(context.Context, string) error { return nil }, true
	}
	v := turnstile.Verifier{Secret: cfg.TurnstileSecretKey, Hostnames: cfg.TurnstileHostnames, Action: turnstileAction, AnySite: test, URL: verifyURL}
	return v.Verify, true
}

// verifyURL is replaced in tests.
var verifyURL = turnstile.DefaultURL

type use struct {
	Tool    string `json:"tool"`
	Variant string `json:"variant"`
	Format  string `json:"format"`
}

func (u use) validate(f map[string]string) {
	if _, ok := documents[u.Tool]; !ok {
		f["tool"] = "invalid"
	}
	if u.Variant != "" && !slug.MatchString(u.Variant) {
		f["variant"] = "invalid"
	}
	if u.Format != "pdf" && u.Format != "xlsx" && u.Format != "template" {
		f["format"] = "invalid"
	}
}

type createRequest struct {
	use
	Email          string `json:"email"`
	Company        string `json:"company"`
	Marketing      bool   `json:"marketing"`
	ConsentVersion string `json:"consent_version"`
	TurnstileToken string `json:"turnstile_token"`
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254 && strings.Contains(s[strings.LastIndex(s, "@"):], ".")
}

func (r *createRequest) validate(pdf, xlsx []byte) error {
	r.Email = strings.ToLower(strings.TrimSpace(r.Email))
	r.Company = strings.Join(strings.FieldsFunc(r.Company, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }), " ")
	f := map[string]string{}
	r.use.validate(f)
	switch {
	case r.Email == "":
		f["email"] = "required"
	case !validEmail(r.Email):
		f["email"] = "invalid_email"
	}
	switch {
	case r.Company == "":
		f["company"] = "required"
	case utf8.RuneCountInString(r.Company) > maxCompany:
		f["company"] = "too_long"
	}
	switch {
	case r.ConsentVersion == "" && r.Marketing:
		f["consent_version"] = "required"
	case r.ConsentVersion != "" && !consentVersion.MatchString(r.ConsentVersion):
		f["consent_version"] = "invalid"
	}
	check := func(field string, b []byte, ok func([]byte) bool) {
		if b != nil && !ok(b) {
			f[field] = "invalid_file"
		}
	}
	check("pdf", pdf, isPDF)
	check("xlsx", xlsx, isPlainXLSX)
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

// readForm reads the parts in memory, so documents never touch the disk.
func readForm(r *http.Request) (req createRequest, pdf, xlsx []byte, err error) {
	bad := func(msg string) error { return httpjson.BadRequest("bad_form", msg) }
	mr, err := r.MultipartReader()
	if err != nil {
		return req, nil, nil, bad("expected multipart/form-data")
	}
	seen := map[string]bool{}
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				return req, nil, nil, httpjson.NewError(http.StatusRequestEntityTooLarge, "file_too_large", "files are limited to 2 MB each")
			}
			return req, nil, nil, bad("could not read the form")
		}
		name := p.FormName()
		limit := int64(MaxFile)
		switch name {
		case "payload":
			limit = maxPayload
		case "pdf", "xlsx":
		default:
			return req, nil, nil, bad("unknown field")
		}
		if seen[name] {
			return req, nil, nil, bad("repeated field")
		}
		seen[name] = true
		b, err := io.ReadAll(io.LimitReader(p, limit+1))
		if err != nil {
			return req, nil, nil, bad("could not read the form")
		}
		if name != "payload" && int64(len(b)) > limit {
			return req, nil, nil, httpjson.Invalid(map[string]string{name: "file_too_large"})
		}
		switch name {
		case "pdf":
			pdf = b
		case "xlsx":
			xlsx = b
		case "payload":
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.DisallowUnknownFields()
			if int64(len(b)) > limit || dec.Decode(&req) != nil {
				return req, nil, nil, httpjson.BadRequest("bad_json", "could not read payload")
			}
		}
	}
	if !seen["payload"] {
		return req, nil, nil, bad("payload is missing")
	}
	return req, pdf, xlsx, nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	// Read what an early answer leaves behind, or the connection is cut and
	// the caller sees a network error instead of the answer.
	defer func() { _, _ = io.Copy(io.Discard, r.Body) }()
	verify, on := verifier(h.d.Cfg)
	if !on {
		return errUnavailable
	}
	req, pdf, xlsx, err := readForm(r)
	if err != nil {
		return err
	}
	// Before Turnstile: a token works once, and the visitor needs it again
	// after fixing a typo.
	if err := req.validate(pdf, xlsx); err != nil {
		return err
	}
	ctx := r.Context()
	if err := verify(ctx, req.TurnstileToken); errors.Is(err, turnstile.ErrFailed) {
		return errTurnstile
	} else if err != nil {
		h.d.Log.Error("tool leads: turnstile not reachable", "err", err)
		return errUnavailable
	}

	files := h.storeFiles(ctx, req, pdf, xlsx)
	var id uuid.UUID
	emailed := false
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		var err error
		id, err = q.UpsertToolLead(ctx, sqlc.UpsertToolLeadParams{Email: req.Email, Company: req.Company, Tool: req.Tool,
			Marketing: req.Marketing, ConsentVersion: req.ConsentVersion})
		if err != nil {
			return err
		}
		if len(files) > 0 {
			sent, err := q.CountToolLeadEmails(ctx, req.Email)
			if err != nil {
				return err
			}
			emailed = sent < MaxEmailsPerDay
		}
		if err := q.InsertToolLeadDownload(ctx, sqlc.InsertToolLeadDownloadParams{LeadID: id, Tool: req.Tool, Variant: req.Variant, Format: req.Format, Emailed: emailed}); err != nil {
			return err
		}
		if !emailed {
			return nil
		}
		return h.queueEmail(ctx, tx, id, req, files)
	})
	if err != nil || !emailed {
		h.dropFiles(ctx, files)
	}
	if err != nil {
		return err
	}
	httpjson.Created(w, map[string]any{"lead_token": newToken(h.d.Cfg.SessionSecret, purposeDownload, id), "emailed": emailed})
	return nil
}

// storeFiles puts the documents where the email worker can fetch them. The
// visitor already has the download, so a storage problem only costs the email.
func (h *handlers) storeFiles(ctx context.Context, req createRequest, pdf, xlsx []byte) []jobs.AttachmentRef {
	if h.d.Files == nil || (pdf == nil && xlsx == nil) {
		return nil
	}
	if sent, err := sqlc.New(h.d.Pool).CountToolLeadEmails(ctx, req.Email); err == nil && sent >= MaxEmailsPerDay {
		return nil // over the limit; the transaction checks again under a lock
	}
	name := documents[req.Tool].file
	if req.Format == "template" {
		name = "template-" + name
	}
	dir := FilesPrefix + uuid.NewString() + "/"
	var out []jobs.AttachmentRef
	for _, f := range []struct {
		body           []byte
		ext, mediaType string
	}{{pdf, ".pdf", pdfType}, {xlsx, ".xlsx", xlsxType}} {
		if f.body == nil {
			continue
		}
		ref := jobs.AttachmentRef{Key: dir + name + f.ext, FileName: name + f.ext, ContentType: f.mediaType}
		if _, err := h.d.Files.Put(ctx, ref.Key, bytes.NewReader(f.body), int64(len(f.body)), ref.ContentType); err != nil {
			h.d.Log.Error("tool leads: document not stored, so not emailed", "err", err)
			h.dropFiles(ctx, out)
			return nil
		}
		out = append(out, ref)
	}
	return out
}

// dropFiles deletes documents that won't be emailed. Whatever is left behind
// goes with the daily clean-up.
func (h *handlers) dropFiles(ctx context.Context, files []jobs.AttachmentRef) {
	for _, f := range files {
		_ = h.d.Files.Delete(context.WithoutCancel(ctx), f.Key)
	}
}

func (h *handlers) queueEmail(ctx context.Context, tx pgx.Tx, id uuid.UUID, req createRequest, files []jobs.AttachmentRef) error {
	const locale = "id" // the site is Indonesian
	msg, err := email.Render("tool_document", locale, map[string]any{
		"Document":       documents[req.Tool].title(locale, req.Format == "template"),
		"URL":            strings.TrimRight(h.d.Cfg.AppBaseURL, "/") + "/sign-up",
		"UnsubscribeURL": h.d.Cfg.SiteBaseURL + "/berhenti-email?token=" + newToken(h.d.Cfg.SessionSecret, purposeUnsubscribe, id),
	}, "Notulen · notulen.id")
	if err != nil {
		return err
	}
	return h.d.Enqueue(ctx, tx, jobs.SendEmailArgs{
		Message: email.Message{Sender: email.SenderNotifications, To: []string{req.Email}, Subject: msg.Subject, HTML: msg.HTML, Text: msg.Text,
			MessageID: "tool-document-" + uuid.NewString()},
		AttachmentKeys: files, ToolLeadID: id.String(),
	})
}

// download records another download by someone who already left their address.
func (h *handlers) download(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		use
		LeadToken string `json:"lead_token"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	id, ok := readToken(h.d.Cfg.SessionSecret, purposeDownload, req.LeadToken)
	if !ok {
		return httpjson.ErrNotFound
	}
	f := map[string]string{}
	if req.use.validate(f); len(f) > 0 {
		return httpjson.Invalid(f)
	}
	err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		n, err := q.TouchToolLead(r.Context(), id)
		if err != nil {
			return err
		}
		if n == 0 {
			return httpjson.ErrNotFound // deleted since
		}
		return q.InsertToolLeadDownload(r.Context(), sqlc.InsertToolLeadDownloadParams{LeadID: id, Tool: req.Tool, Variant: req.Variant, Format: req.Format})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// unsubscribe ends marketing consent. It also succeeds for a lead that was
// deleted: there is nothing left to email.
func (h *handlers) unsubscribe(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Token string `json:"token"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	id, ok := readToken(h.d.Cfg.SessionSecret, purposeUnsubscribe, req.Token)
	if !ok {
		return httpjson.ErrNotFound
	}
	if err := sqlc.New(h.d.Pool).UnsubscribeToolLead(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
