package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionCookieName is the cookie that carries the opaque session token. The
// raw token is what the browser stores; we only ever persist sha256(token).
const SessionCookieName = "notulen_session"

// SessionLifetime is how long a freshly issued session is valid before the
// user must sign in again. Refreshed in-place on activity by Authenticate().
const SessionLifetime = 30 * 24 * time.Hour

// Session is one authenticated session. Two callers care: the auth handlers
// (issuing/revoking) and the Authenticate middleware (validating).
type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	IPAddress  string
	UserAgent  string
	LastSeenAt time.Time
	ExpiresAt  time.Time
	CreatedAt  time.Time
}

// SessionManager owns session lifecycle: issue, look up by cookie, rotate,
// revoke. Backed by the sessions table.
type SessionManager struct {
	pool   *pgxpool.Pool
	secure bool // emit Secure cookies; off in dev http://, on in prod https://
}

// NewSessionManager constructs a manager. secure should be true in any env
// served over HTTPS — the cookie is rejected by browsers on http otherwise.
func NewSessionManager(pool *pgxpool.Pool, secure bool) *SessionManager {
	return &SessionManager{pool: pool, secure: secure}
}

// Issue creates a session for userID, persists its hashed token, and returns
// the raw token plus the Session row. The caller is responsible for setting
// the cookie on the response (use SetCookie).
func (m *SessionManager) Issue(ctx context.Context, userID uuid.UUID, ip, ua string) (token string, sess Session, err error) {
	plaintext, hash, err := GenerateToken()
	if err != nil {
		return "", Session{}, err
	}

	now := time.Now().UTC()
	expires := now.Add(SessionLifetime)

	row := m.pool.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, ip_address, user_agent, expires_at, last_seen_at)
		VALUES ($1, $2, NULLIF($3, '')::inet, NULLIF($4, ''), $5, $6)
		RETURNING id, user_id, COALESCE(host(ip_address), ''), COALESCE(user_agent, ''), last_seen_at, expires_at, created_at
	`, userID, hash, ip, ua, expires, now)

	if err := row.Scan(&sess.ID, &sess.UserID, &sess.IPAddress, &sess.UserAgent,
		&sess.LastSeenAt, &sess.ExpiresAt, &sess.CreatedAt); err != nil {
		return "", Session{}, fmt.Errorf("session.Issue: %w", err)
	}
	return plaintext, sess, nil
}

// Lookup resolves a raw session token (from the cookie) to a Session, or
// returns ErrSessionNotFound for any non-recoverable case (missing, expired,
// revoked). Updates last_seen_at as a side effect.
func (m *SessionManager) Lookup(ctx context.Context, plaintext string) (Session, error) {
	hash, err := HashToken(plaintext)
	if err != nil {
		return Session{}, ErrSessionNotFound
	}

	now := time.Now().UTC()
	var s Session
	row := m.pool.QueryRow(ctx, `
		UPDATE sessions
		SET last_seen_at = $2
		WHERE token_hash = $1
		  AND revoked_at IS NULL
		  AND expires_at > $2
		RETURNING id, user_id, COALESCE(host(ip_address), ''), COALESCE(user_agent, ''), last_seen_at, expires_at, created_at
	`, hash, now)

	if err := row.Scan(&s.ID, &s.UserID, &s.IPAddress, &s.UserAgent,
		&s.LastSeenAt, &s.ExpiresAt, &s.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, ErrSessionNotFound
		}
		return Session{}, fmt.Errorf("session.Lookup: %w", err)
	}
	return s, nil
}

// Revoke marks the session row revoked. Subsequent Lookup calls for the same
// token will return ErrSessionNotFound.
func (m *SessionManager) Revoke(ctx context.Context, sessionID uuid.UUID) error {
	_, err := m.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL
	`, sessionID)
	if err != nil {
		return fmt.Errorf("session.Revoke: %w", err)
	}
	return nil
}

// RevokeAllForUser revokes every active session for a user — used after a
// successful password reset so old cookies stop working.
func (m *SessionManager) RevokeAllForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := m.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL
	`, userID)
	if err != nil {
		return fmt.Errorf("session.RevokeAllForUser: %w", err)
	}
	return nil
}

// SetCookie writes the session cookie on the response.
func (m *SessionManager) SetCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearCookie expires the session cookie client-side. Call on sign-out.
func (m *SessionManager) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ErrSessionNotFound is the canonical "not authenticated" error: the cookie
// was missing, malformed, expired, revoked, or never existed. Handlers
// should treat all of those identically.
var ErrSessionNotFound = errors.New("auth: session not found")
