package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimit_AllowsThenBlocks(t *testing.T) {
	t.Parallel()

	rl := NewRateLimit(3, time.Hour, func(_ *http.Request) string { return "fixed-key" })
	handler := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 1; i <= 3; i++ {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i, rr.Code)
		}
	}

	// Fourth request must be rejected.
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/", nil))
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("4th request: status = %d, want 429", rr.Code)
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header missing on 429")
	}
}

func TestRateLimit_KeyIsolation(t *testing.T) {
	t.Parallel()

	keyHeader := "X-Test-Key"
	rl := NewRateLimit(1, time.Hour, func(r *http.Request) string { return r.Header.Get(keyHeader) })
	handler := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, key := range []string{"a", "b", "c"} {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set(keyHeader, key)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("key %s: status = %d, want 200", key, rr.Code)
		}
	}

	// Hitting "a" again should now be limited (its bucket is exhausted).
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(keyHeader, "a")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("repeat key: status = %d, want 429", rr.Code)
	}
}

func TestClientIP(t *testing.T) {
	t.Parallel()
	t.Run("from XFF leftmost", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
		r.RemoteAddr = "10.0.0.1:1234"
		if got := ClientIP(r); got != "1.2.3.4" {
			t.Errorf("ClientIP = %q, want 1.2.3.4", got)
		}
	})
	t.Run("falls back to RemoteAddr", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "10.0.0.1:1234"
		if got := ClientIP(r); got != "10.0.0.1" {
			t.Errorf("ClientIP = %q, want 10.0.0.1", got)
		}
	})
}
