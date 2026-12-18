// Package middleware contains cross-cutting HTTP middleware shared between
// route groups. CSRF protection (double-submit cookie) and token-bucket rate
// limiting live here.
package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
)

// CSRFCookieName is the cookie carrying the CSRF token. Not HttpOnly so the
// SPA can read it and echo it in the X-CSRF-Token header.
const CSRFCookieName = "notulen_csrf"

// CSRFHeaderName is the request header callers must set to the cookie value
// on every state-changing request.
const CSRFHeaderName = "X-CSRF-Token"

const csrfTokenBytes = 32

// CSRF enforces the double-submit-cookie pattern:
//
//   - GET/HEAD/OPTIONS: never blocked. Sets the CSRF cookie if absent so the
//     SPA always has one to echo back.
//   - everything else: requires the X-CSRF-Token header to match the cookie.
//     Constant-time compare; mismatch returns 403 with a JSON error.
//
// Because the cookie is SameSite=Lax and not HttpOnly, third-party origins
// can't set it (SameSite) and can't read ours (CORS), so an attacker has no
// way to put the right value in the header.
func CSRF(secure bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, _ := r.Cookie(CSRFCookieName)
			if cookie == nil || cookie.Value == "" {
				token, err := newCSRFToken()
				if err != nil {
					http.Error(w, "csrf init failed", http.StatusInternalServerError)
					return
				}
				setCSRFCookie(w, token, secure)
				cookie = &http.Cookie{Name: CSRFCookieName, Value: token}
				r.AddCookie(cookie) // so IssueCSRF downstream returns this same token
			}

			if isSafe(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			header := r.Header.Get(CSRFHeaderName)
			if header == "" || subtle.ConstantTimeCompare([]byte(header), []byte(cookie.Value)) != 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "csrf_failed", "message": "csrf token missing or mismatched"}})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// IssueCSRF is a small handler that ensures the CSRF cookie is set and
// returns its value in the response body. Frontends call it once on app load.
func IssueCSRF(secure bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, _ := r.Cookie(CSRFCookieName)
		token := ""
		if cookie != nil {
			token = cookie.Value
		}
		if token == "" {
			t, err := newCSRFToken()
			if err != nil {
				http.Error(w, "csrf init failed", http.StatusInternalServerError)
				return
			}
			token = t
			setCSRFCookie(w, token, secure)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"csrf_token": token})
	}
}

func newCSRFToken() (string, error) {
	b := make([]byte, csrfTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func setCSRFCookie(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: false, // SPA reads this — that's the whole point of double-submit
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func isSafe(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}
