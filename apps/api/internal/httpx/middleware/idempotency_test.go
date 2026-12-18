package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// newIdempotencyRouter mounts the middleware on a business-scoped route so
// chi.URLParam("businessId") resolves the same way it does in production.
func newIdempotencyRouter(next http.HandlerFunc) http.Handler {
	r := chi.NewRouter()
	r.With(RequireIdempotencyKey(&IdempotencyStore{})).
		Post("/tenants/{businessId}/deliver", next)
	return r
}

func TestIdempotency_MissingKeyRejected(t *testing.T) {
	t.Parallel()
	called := false
	h := newIdempotencyRouter(func(w http.ResponseWriter, _ *http.Request) { called = true })

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/tenants/t1/deliver", nil))

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rr.Code)
	}
	if called {
		t.Error("handler ran despite missing Idempotency-Key")
	}
	if !strings.Contains(rr.Body.String(), "idempotency_key_required") {
		t.Errorf("body = %s, want idempotency_key_required", rr.Body.String())
	}
}

func TestIdempotency_KeyTooLongRejected(t *testing.T) {
	t.Parallel()
	h := newIdempotencyRouter(func(http.ResponseWriter, *http.Request) {})

	req := httptest.NewRequest(http.MethodPost, "/tenants/t1/deliver", nil)
	req.Header.Set(IdempotencyKeyHeader, strings.Repeat("x", maxIdempotencyKeyLen+1))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "idempotency_key_too_long") {
		t.Errorf("body = %s, want idempotency_key_too_long", rr.Body.String())
	}
}

func TestIdempotency_TenantParamRequired(t *testing.T) {
	t.Parallel()
	// Mount without a {businessId} param — the middleware must refuse rather
	// than pass an empty tenant scope down to the store.
	r := chi.NewRouter()
	r.With(RequireIdempotencyKey(&IdempotencyStore{})).
		Post("/deliver", func(http.ResponseWriter, *http.Request) {})

	req := httptest.NewRequest(http.MethodPost, "/deliver", nil)
	req.Header.Set(IdempotencyKeyHeader, "abc123")
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "business_required") {
		t.Errorf("body = %s, want business_required", rr.Body.String())
	}
}
