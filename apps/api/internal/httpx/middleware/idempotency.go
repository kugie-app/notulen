package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	IdempotencyKeyHeader = "Idempotency-Key"
	idempotencyKeyTTL    = 24 * time.Hour
	maxIdempotencyKeyLen = 255
)

// IdempotencyStore persists and retrieves idempotency key results.
type IdempotencyStore struct {
	pool *pgxpool.Pool
}

// NewIdempotencyStore constructs an IdempotencyStore backed by pool.
func NewIdempotencyStore(pool *pgxpool.Pool) *IdempotencyStore {
	return &IdempotencyStore{pool: pool}
}

// RequireIdempotencyKey returns middleware that:
//  1. Requires the Idempotency-Key header — 400 if missing.
//  2. Short-circuits with the cached response if the key was seen before.
//  3. Computes a SHA256 of the request body and stores the key + result.
//  4. Returns 409 if the same key is replayed with a different body.
func RequireIdempotencyKey(store *IdempotencyStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get(IdempotencyKeyHeader)
			if key == "" {
				writeIdempotencyError(w, http.StatusBadRequest, "idempotency_key_required",
					"Idempotency-Key header is required on this endpoint")
				return
			}
			if len(key) > maxIdempotencyKeyLen {
				writeIdempotencyError(w, http.StatusBadRequest, "idempotency_key_too_long",
					fmt.Sprintf("Idempotency-Key must be %d characters or fewer", maxIdempotencyKeyLen))
				return
			}

			// Read + buffer the body so we can hash it and pass it downstream.
			body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil {
				writeIdempotencyError(w, http.StatusInternalServerError, "internal_error", "failed to read body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))

			reqHash := hashBody(body)

			// business_id scopes the key. The routes this middleware guards all
			// carry it as a chi URL param.
			businessID := chi.URLParam(r, "businessId")
			if businessID == "" {
				writeIdempotencyError(w, http.StatusBadRequest, "business_required",
					"idempotency requires a business-scoped route")
				return
			}

			// Look up existing key.
			existing, err := store.get(r.Context(), businessID, key)
			if err == nil {
				// Key exists — check for body mismatch.
				if existing.requestHash != reqHash {
					writeIdempotencyError(w, http.StatusConflict, "idempotency_key_conflict",
						"Idempotency-Key was already used with a different request body")
					return
				}
				// Replay cached response.
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Idempotency-Replayed", "true")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(existing.response)
				return
			}

			// Key not seen — capture response.
			rec := &responseRecorder{ResponseWriter: w, body: &bytes.Buffer{}, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			// Persist only successful responses.
			if rec.status >= 200 && rec.status < 300 {
				_ = store.set(r.Context(), businessID, key, reqHash, rec.body.Bytes())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Storage
// ---------------------------------------------------------------------------

type idempotencyRow struct {
	requestHash string
	response    []byte
}

func (s *IdempotencyStore) get(ctx context.Context, businessID, key string) (idempotencyRow, error) {
	var row idempotencyRow
	err := s.pool.QueryRow(ctx, `
		SELECT request_hash, response
		FROM idempotency_keys
		WHERE business_id = $1::uuid AND key = $2
		  AND created_at > now() - interval '24 hours'
	`, businessID, key).Scan(&row.requestHash, &row.response)
	if err != nil {
		return idempotencyRow{}, err
	}
	return row, nil
}

func (s *IdempotencyStore) set(ctx context.Context, businessID, key, requestHash string, response []byte) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO idempotency_keys (business_id, key, request_hash, response)
		VALUES ($1::uuid, $2, $3, $4::jsonb)
		ON CONFLICT (business_id, key) DO NOTHING
	`, businessID, key, requestHash, response)
	return err
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func hashBody(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// responseRecorder captures the response body for caching.
type responseRecorder struct {
	http.ResponseWriter
	body   *bytes.Buffer
	status int
}

func (r *responseRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

func writeIdempotencyError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}

// OptionalIdempotency applies RequireIdempotencyKey to POST requests that
// carry an Idempotency-Key header and passes everything else through. The web
// app sends a key with every write so a retried save (after a dropped
// connection or from the offline queue) never creates a second document.
func OptionalIdempotency(store *IdempotencyStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		guarded := RequireIdempotencyKey(store)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.Header.Get(IdempotencyKeyHeader) != "" && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
				guarded.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
