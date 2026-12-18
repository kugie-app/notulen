// Package httpx builds the top-level router: shared middleware, CORS, health,
// auth, and every registered module under /api/v1/businesses/{businessId}.
package httpx

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/kugie-app/notulen/apps/api/internal/account"
	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/businesses"
	"github.com/kugie-app/notulen/apps/api/internal/health"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/httpx/middleware"
	"github.com/kugie-app/notulen/apps/api/internal/shapes"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Extra lets cmd wire handlers that live outside the module registry (MCP, OAuth).
type Extra struct {
	MCP      http.Handler
	MCPOAuth http.Handler
}

// NewRouter builds the API router.
func NewRouter(d *app.Deps, sessions *auth.SessionManager, extra Extra) http.Handler {
	httpjson.OnInternal = func(r *http.Request, err error) {
		d.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err, "request_id", chimw.GetReqID(r.Context()))
	}
	r := chi.NewRouter()
	r.Use(chimw.RequestID, chimw.RealIP, chimw.Recoverer, requestLog(d.Log))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   d.Cfg.CORSOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", middleware.CSRFHeaderName, middleware.IdempotencyKeyHeader, "MCP-Protocol-Version", "Mcp-Session-Id", "If-None-Match"},
		ExposedHeaders:   []string{"Content-Disposition", "WWW-Authenticate", "Mcp-Session-Id", "electric-handle", "electric-offset", "electric-schema", "electric-cursor", "electric-up-to-date", "ETag"},
		AllowCredentials: true,
		MaxAge:           600,
	}))
	r.Mount("/", health.Routes(d.Pool))

	secure := d.Cfg.IsProduction()
	idem := middleware.NewIdempotencyStore(d.Pool)
	r.Route("/api/v1", func(api chi.Router) {
		api.Use(chimw.Timeout(90 * time.Second))
		// Public, unauthenticated pages (public invoice view). No CSRF: GET only
		// plus token-authenticated POSTs.
		api.Route("/public", func(pub chi.Router) {
			businesses.PublicRoutes(pub, d)
			for _, m := range app.Modules() {
				if m.Public != nil {
					m.Public(pub, d)
				}
			}
		})
		api.Group(func(g chi.Router) {
			g.Use(middleware.CSRF(secure))
			g.Mount("/auth", account.Routes(d, sessions))
			g.Group(func(authed chi.Router) {
				authed.Use(auth.Authenticate(sessions, true))
				businesses.UserRoutes(authed, d)
				for _, m := range app.Modules() {
					if m.User != nil {
						m.User(authed, d)
					}
				}
				authed.Route("/businesses/{businessId}", func(br chi.Router) {
					br.Use(tenancy.Middleware(d.Pool))
					br.Use(middleware.OptionalIdempotency(idem))
					businesses.Mount(br, d)
					shapes.Mount(br, d)
					for _, m := range app.Modules() {
						if m.Mount != nil {
							m.Mount(br, d)
						}
					}
				})
			})
		})
	})
	if extra.MCP != nil {
		r.Handle("/mcp", extra.MCP)
	}
	if extra.MCPOAuth != nil {
		r.Mount("/oauth", extra.MCPOAuth)
		r.Handle("/.well-known/oauth-authorization-server", extra.MCPOAuth)
		r.Handle("/.well-known/oauth-protected-resource", extra.MCPOAuth)
		r.Handle("/.well-known/oauth-protected-resource/mcp", extra.MCPOAuth)
	}
	return r
}

func requestLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()
			defer func() {
				log.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
					"ms", time.Since(start).Milliseconds(), "request_id", chimw.GetReqID(r.Context()))
			}()
			next.ServeHTTP(ww, r)
		})
	}
}
