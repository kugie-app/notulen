package auth

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Authenticate is the middleware that resolves the session cookie into an
// auth.Session attached to the request context. Two modes:
//
//   - required = true (default): unauthenticated requests get 401 + JSON body.
//     Use for protected /api/v1/... routes.
//   - required = false: unauthenticated requests pass through with no session
//     attached; downstream handlers may check FromContext to branch. Use for
//     endpoints like /auth/csrf that work either way.
func Authenticate(sm *SessionManager, required bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(SessionCookieName)
			if err != nil || cookie.Value == "" {
				if required {
					writeAuthError(w, http.StatusUnauthorized, "unauthenticated")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			sess, err := sm.Lookup(r.Context(), cookie.Value)
			if err != nil {
				if errors.Is(err, ErrSessionNotFound) {
					if required {
						writeAuthError(w, http.StatusUnauthorized, "session expired or invalid")
						return
					}
					next.ServeHTTP(w, r)
					return
				}
				writeAuthError(w, http.StatusInternalServerError, "session lookup failed")
				return
			}

			next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), sess)))
		})
	}
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
