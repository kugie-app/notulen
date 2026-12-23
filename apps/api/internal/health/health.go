// Package health exposes liveness and readiness probes.
//
// /healthz is a lightweight liveness check — it should never fail unless the
// process is wedged. /readyz pings every dependency the API needs to serve
// traffic (currently: Postgres) and returns 503 with the offending dependency
// named if any are unreachable.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/backup"
	"github.com/kugie-app/notulen/apps/api/internal/buildinfo"
)

// Routes returns an http.Handler that mounts the health endpoints under "/".
// pool may be nil during early bring-up, in which case /readyz reports the DB
// as "unconfigured" rather than failing.
// The state of the nightly backup is reported too, but never fails the check.
func Routes(pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.Get("/healthz", liveness)
	r.Get("/readyz", readiness(pool))
	return r
}

func liveness(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": buildinfo.Version, "revision": buildinfo.Revision})
}

func readiness(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		checks := map[string]string{}

		if pool == nil {
			checks["postgres"] = "unconfigured"
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "not_ready",
				"checks": checks,
			})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			checks["postgres"] = "down"
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "not_ready",
				"checks": checks,
			})
			return
		}
		checks["postgres"] = "ok"
		// Informative only: an old backup is no reason to stop serving.
		if s, err := backup.Status(ctx, pool, time.Now()); err != nil {
			checks["backup"] = "unknown"
		} else {
			checks["backup"] = s
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ready",
			"checks": checks,
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
