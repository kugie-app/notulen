// Package tenancy resolves the business a request is acting on and enforces
// membership and the permission matrix. Every business-scoped route lives
// under /api/v1/businesses/{businessId}/... and goes through Middleware.
package tenancy

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
)

// Business is the per-request view of the current business and the caller's
// standing in it.
type Business struct {
	ID       uuid.UUID
	Name     string
	Plan     string // free | pro
	PlanUntil *time.Time
	LockDate *time.Time
	Locale   string
	UserID   uuid.UUID
	UserName string
	Role     string
	Grants   Grants
	// Agent is set when the request comes through the MCP server.
	Agent    string
}

// IsPro reports whether the business is on an active Pro plan.
func (b Business) IsPro() bool {
	if b.Plan != "pro" {
		return false
	}
	return b.PlanUntil == nil || !time.Now().After(b.PlanUntil.Add(24*time.Hour))
}

// Can reports whether the caller may do action on module.
func (b Business) Can(m Module, a Action) bool { return b.Grants.Has(m, a) }

type ctxKey struct{}

// With attaches b to ctx.
func With(ctx context.Context, b Business) context.Context { return context.WithValue(ctx, ctxKey{}, b) }

// From returns the business attached by Middleware. It panics if missing,
// because a business route without the middleware is a programming error.
func From(ctx context.Context) Business {
	b, ok := ctx.Value(ctxKey{}).(Business)
	if !ok {
		panic("tenancy: no business in context")
	}
	return b
}

// Lookup is optional access for code shared with non-business routes.
func Lookup(ctx context.Context) (Business, bool) {
	b, ok := ctx.Value(ctxKey{}).(Business)
	return b, ok
}

// Load reads the business and the user's membership.
func Load(ctx context.Context, q dbx.Querier, businessID, userID uuid.UUID) (Business, error) {
	var b Business
	var perms []byte
	err := q.QueryRow(ctx, `
		SELECT b.id, b.name, b.plan, b.plan_until, b.lock_date, b.locale, m.role, m.permissions, u.id, u.name
		FROM businesses b
		JOIN memberships m ON m.business_id = b.id AND m.user_id = $2
		JOIN users u ON u.id = m.user_id
		WHERE b.id = $1`, businessID, userID).
		Scan(&b.ID, &b.Name, &b.Plan, &b.PlanUntil, &b.LockDate, &b.Locale, &b.Role, &perms, &b.UserID, &b.UserName)
	if err != nil {
		if dbx.IsNoRows(err) {
			return Business{}, httpjson.ErrNotFound
		}
		return Business{}, err
	}
	b.Grants = RoleDefaults(b.Role)
	if len(perms) > 0 && b.Role != "owner" {
		var override map[Module][]Action
		if json.Unmarshal(perms, &override) == nil {
			for m, a := range override {
				b.Grants[m] = a
			}
		}
	}
	return b, nil
}

// Middleware resolves {businessId} for an authenticated user. Non-members get
// 404 so business IDs can't be probed.
func Middleware(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID, err := auth.UserIDFromContext(r.Context())
			if err != nil {
				httpjson.Fail(w, httpjson.ErrUnauthorized)
				return
			}
			id, err := uuid.Parse(chi.URLParam(r, "businessId"))
			if err != nil {
				httpjson.Fail(w, httpjson.ErrNotFound)
				return
			}
			b, err := Load(r.Context(), pool, id, userID)
			if err != nil {
				httpjson.Fail(w, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(With(r.Context(), b)))
		})
	}
}

// Require returns middleware that rejects callers lacking action on module.
func Require(m Module, a Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !From(r.Context()).Can(m, a) {
				httpjson.Fail(w, httpjson.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Check returns ErrForbidden unless the caller may do action on module. Use
// inside handlers when the action depends on the request.
func Check(ctx context.Context, m Module, a Action) error {
	if !From(ctx).Can(m, a) {
		return httpjson.ErrForbidden
	}
	return nil
}

// CheckLockDate rejects changes dated on or before the business lock date.
func CheckLockDate(ctx context.Context, date time.Time) error {
	b, ok := Lookup(ctx)
	if ok && b.LockDate != nil && !date.After(*b.LockDate) {
		return httpjson.Conflict("period_locked", "this date is in a locked period")
	}
	return nil
}
