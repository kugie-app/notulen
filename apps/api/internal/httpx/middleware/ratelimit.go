package middleware

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimit is an in-memory per-key token-bucket limiter suitable for a
// single-instance deployment. Replace with a Redis-backed limiter when we
// scale horizontally (M5+).
//
// Buckets are evicted lazily — when the limiter sees a key it hasn't seen
// in 2*window, it resets that key's bucket. No background goroutine to
// leak.
type RateLimit struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	max     int           // requests permitted per window
	window  time.Duration // length of the rolling window
	keyFn   func(*http.Request) string
}

type bucket struct {
	count   int
	resetAt time.Time
}

// NewRateLimit returns a limiter that permits max requests per window per
// key. keyFn picks the bucket for each request; nil defaults to the client IP.
func NewRateLimit(max int, window time.Duration, keyFn func(*http.Request) string) *RateLimit {
	if keyFn == nil {
		keyFn = ClientIP
	}
	return &RateLimit{
		buckets: make(map[string]*bucket),
		max:     max,
		window:  window,
		keyFn:   keyFn,
	}
}

// Middleware wraps a handler chain. Returns 429 with JSON + Retry-After when
// the bucket is exhausted.
func (r *RateLimit) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := r.keyFn(req)
		ok, retryAfter := r.allow(key)
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "rate limit exceeded"})
			return
		}
		next.ServeHTTP(w, req)
	})
}

func (r *RateLimit) allow(key string) (bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	b, ok := r.buckets[key]
	if !ok || now.After(b.resetAt) {
		r.buckets[key] = &bucket{count: 1, resetAt: now.Add(r.window)}
		// Lazy eviction sweep: keep the map from growing unboundedly. Cheap
		// because we only run it when (re)creating a bucket.
		if len(r.buckets) > 1024 {
			cutoff := now.Add(-r.window)
			for k, v := range r.buckets {
				if v.resetAt.Before(cutoff) {
					delete(r.buckets, k)
				}
			}
		}
		return true, 0
	}
	if b.count >= r.max {
		return false, time.Until(b.resetAt)
	}
	b.count++
	return true, 0
}

// ClientIP extracts the client's IP, preferring X-Forwarded-For (set by chi's
// RealIP middleware in our router) and falling back to RemoteAddr.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// XFF is a comma-separated list — leftmost is the original client.
		if comma := strings.IndexByte(xff, ','); comma >= 0 {
			return strings.TrimSpace(xff[:comma])
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
