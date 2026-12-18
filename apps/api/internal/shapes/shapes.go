// Package shapes is the authorising proxy in front of ElectricSQL. The
// browser asks for /businesses/{id}/shapes/{table}; the proxy checks the
// session and membership (tenancy middleware), checks the table is on the
// allowlist and that the caller may view its module, then forwards to
// Electric with a forced business_id filter. Electric itself is never
// reachable from the internet.
package shapes

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Client params Electric understands that we pass through. Anything else
// (notably where, table, columns, params) is set by the proxy only.
var passthrough = []string{"offset", "handle", "live", "cursor", "replica", "log"}

// Mount adds GET /shapes/{table}.
func Mount(r chi.Router, d *app.Deps) {
	client := &http.Client{Timeout: 70 * time.Second} // Electric long-polls for up to ~20s
	r.Get("/shapes/{table}", func(w http.ResponseWriter, req *http.Request) {
		table := chi.URLParam(req, "table")
		if !app.IsSyncTable(table) {
			httpjson.Fail(w, httpjson.ErrNotFound)
			return
		}
		b := tenancy.From(req.Context())
		if m, ok := TableModule[table]; ok && !b.Can(m, tenancy.View) {
			httpjson.Fail(w, httpjson.ErrForbidden)
			return
		}
		target, err := url.Parse(strings.TrimSuffix(d.Cfg.ElectricURL, "/") + "/v1/shape")
		if err != nil {
			httpjson.Fail(w, err)
			return
		}
		q := url.Values{}
		in := req.URL.Query()
		for _, k := range passthrough {
			if v := in.Get(k); v != "" {
				q.Set(k, v)
			}
		}
		if q.Get("offset") == "" {
			q.Set("offset", "-1")
		}
		q.Set("table", table)
		q.Set("where", "business_id = $1")
		q.Set("params[1]", b.ID.String())
		if d.Cfg.ElectricSecret != "" {
			q.Set("secret", d.Cfg.ElectricSecret)
		}
		target.RawQuery = q.Encode()

		up, err := http.NewRequestWithContext(req.Context(), http.MethodGet, target.String(), nil)
		if err != nil {
			httpjson.Fail(w, err)
			return
		}
		if v := req.Header.Get("If-None-Match"); v != "" {
			up.Header.Set("If-None-Match", v)
		}
		resp, err := client.Do(up)
		if err != nil {
			d.Log.Warn("electric unreachable", "err", err)
			httpjson.Fail(w, httpjson.NewError(http.StatusBadGateway, "sync_unavailable", "live sync is unavailable"))
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			lk := strings.ToLower(k)
			if strings.HasPrefix(lk, "electric-") || lk == "content-type" || lk == "cache-control" || lk == "etag" {
				for _, v := range vs {
					w.Header().Add(k, v)
				}
			}
		}
		// Responses are per business and per user's permissions: never share caches.
		w.Header().Set("Vary", "Cookie")
		w.Header().Set("Cache-Control", "private, "+strings.TrimPrefix(resp.Header.Get("Cache-Control"), "public, "))
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

// TableModule maps synced tables to the permission module needed to read them.
// Modules add their tables here from init().
var TableModule = map[string]tenancy.Module{
	"accounts":        tenancy.ModLedger,
	"journal_entries": tenancy.ModLedger,
}

func init() {
	app.SyncTable("accounts", "journal_entries")
}
