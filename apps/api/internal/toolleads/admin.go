package toolleads

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
)

// listLimit is how many leads the admin list shows; the export has them all.
const listLimit = 500

var wib = time.FixedZone("WIB", 7*3600)

// AdminRoutes adds the lead list to r, which must only let Kugie admins through.
func AdminRoutes(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	r.Method("GET", "/tool-leads", httpjson.Handler(h.adminList))
	r.Method("GET", "/tool-leads/export", httpjson.Handler(h.adminExport))
	r.Method("DELETE", "/tool-leads/{id}", httpjson.Handler(h.adminDelete))
}

// filters reads ?tool=, ?subscribed=true (opted in and not unsubscribed),
// ?converted=true|false and ?q= (email or company).
func filters(r *http.Request) (sqlc.ListToolLeadsParams, error) {
	q := r.URL.Query()
	p := sqlc.ListToolLeadsParams{Tool: q.Get("tool"), Search: strings.TrimSpace(q.Get("q"))}
	bad := map[string]string{}
	if _, ok := documents[p.Tool]; p.Tool != "" && !ok {
		bad["tool"] = "invalid"
	}
	if v := q.Get("subscribed"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad["subscribed"] = "invalid"
		}
		p.Subscribed = b
	}
	if v := q.Get("converted"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad["converted"] = "invalid"
		}
		p.Converted = &b
	}
	if len(bad) > 0 {
		return p, httpjson.Invalid(bad)
	}
	return p, nil
}

func (h *handlers) adminList(w http.ResponseWriter, r *http.Request) error {
	p, err := filters(r)
	if err != nil {
		return err
	}
	lim := int32(listLimit)
	p.Lim = &lim
	rows, err := sqlc.New(h.d.Pool).ListToolLeads(r.Context(), p)
	if err != nil {
		return err
	}
	total := int64(0)
	if len(rows) > 0 {
		total = rows[0].Total
	}
	if rows == nil {
		rows = []sqlc.ListToolLeadsRow{}
	}
	httpjson.OK(w, map[string]any{"leads": rows, "total": total})
	return nil
}

func (h *handlers) adminExport(w http.ResponseWriter, r *http.Request) error {
	p, err := filters(r)
	if err != nil {
		return err
	}
	rows, err := sqlc.New(h.d.Pool).ListToolLeads(r.Context(), p)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("\uFEFF") // so spreadsheets read it as UTF-8
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"email", "company", "first_tool", "tools", "downloads", "marketing", "consent_version", "consent_at",
		"unsubscribed_at", "email_refused_at", "converted_at", "created_at", "last_contact_at"})
	for _, l := range rows {
		_ = cw.Write([]string{csvText(l.Email), csvText(l.Company), l.FirstTool, strings.Join(l.Tools, " "), strconv.FormatInt(l.Downloads, 10),
			strconv.FormatBool(l.Marketing && l.UnsubscribedAt == nil), csvText(l.MarketingVersion), stamp(l.MarketingAt),
			stamp(l.UnsubscribedAt), stamp(l.EmailRefusedAt), stamp(l.ConvertedAt), stamp(&l.CreatedAt), stamp(&l.LastContactAt)})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	uid, _ := auth.UserIDFromContext(r.Context())
	h.d.Log.Info("tool leads exported by admin", "user_id", uid, "rows", len(rows))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tool-leads-`+time.Now().In(wib).Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
	return nil
}

func stamp(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(wib).Format("2006-01-02 15:04")
}

// csvText keeps a spreadsheet from running what a visitor typed as a formula,
// by putting an apostrophe before anything it could read as one.
func csvText(s string) string {
	// Where the decimal sign is a comma, spreadsheets split cells on ";".
	s = strings.ReplaceAll(s, ";", ",")
	if t := strings.TrimSpace(s); t != "" && strings.ContainsAny(t[:1], "=+-@") {
		return "'" + s
	}
	for _, wide := range []string{"＝", "＋", "－", "＠"} { // some spreadsheets read these the same way
		if strings.HasPrefix(strings.TrimSpace(s), wide) {
			return "'" + s
		}
	}
	return s
}

func (h *handlers) adminDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	n, err := sqlc.New(h.d.Pool).DeleteToolLead(r.Context(), id)
	if err != nil {
		return err
	}
	if n == 0 {
		return httpjson.ErrNotFound
	}
	uid, _ := auth.UserIDFromContext(r.Context())
	h.d.Log.Info("tool lead deleted by admin", "user_id", uid, "lead_id", id)
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}
