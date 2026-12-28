// Package account serves sign-up, sign-in (password and magic link), email
// verification, password reset and the current user. Sign-up creates the
// first business together with the user and asks the three lead questions
// (what they sell, team size, rough revenue).
package account

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/auth"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/httpx/middleware"
	"github.com/kugie-app/notulen/apps/api/internal/toolleads"
)

// MinPasswordLength follows OWASP: long beats complex.
const MinPasswordLength = 10

// Handlers holds dependencies.
type Handlers struct {
	d        *app.Deps
	sessions *auth.SessionManager
}

var dummyHash string

func init() {
	h, err := auth.HashPassword("never-matches-anything-but-burns-the-same-cycles")
	if err != nil {
		panic(err)
	}
	dummyHash = h
}

// Routes mounts /api/v1/auth.
func Routes(d *app.Deps, sessions *auth.SessionManager) http.Handler {
	h := &Handlers{d: d, sessions: sessions}
	r := chi.NewRouter()
	tight := middleware.NewRateLimit(5, time.Minute, nil)
	normal := middleware.NewRateLimit(20, time.Minute, nil)

	r.Get("/csrf", middleware.IssueCSRF(d.Cfg.IsProduction()))
	r.Group(func(g chi.Router) {
		g.Use(tight.Middleware)
		g.Method("POST", "/sign-up", httpjson.Handler(h.signUp))
		g.Method("POST", "/magic-link", httpjson.Handler(h.requestMagicLink))
		g.Method("POST", "/forgot-password", httpjson.Handler(h.forgotPassword))
	})
	r.Group(func(g chi.Router) {
		g.Use(normal.Middleware)
		g.Method("POST", "/sign-in", httpjson.Handler(h.signIn))
		g.Method("POST", "/magic-link/consume", httpjson.Handler(h.consumeMagicLink))
		g.Method("POST", "/verify-email", httpjson.Handler(h.verifyEmail))
		g.Method("POST", "/reset-password", httpjson.Handler(h.resetPassword))
	})
	r.Method("POST", "/sign-out", httpjson.Handler(h.signOut))
	r.Group(func(g chi.Router) {
		g.Use(auth.Authenticate(sessions, true))
		g.Method("GET", "/me", httpjson.Handler(h.me))
		g.Method("PATCH", "/me", httpjson.Handler(h.updateMe))
		g.Method("POST", "/resend-verification", httpjson.Handler(h.resendVerification))
	})
	return r
}

// SignUpRequest is the sign-up form.
type SignUpRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Locale   string `json:"locale"`
	Business struct {
		Name        string `json:"name"`
		Sells       string `json:"sells"`        // goods | services | both
		TeamSize    string `json:"team_size"`    // 1 | 2-10 | 11-50 | 51+
		RevenueBand string `json:"revenue_band"` // <500jt | 500jt-4.8m | 4.8m-50m | >50m
	} `json:"business"`
}

func normEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

func locale(s string) string {
	if s == "en" {
		return "en"
	}
	return "id"
}

func (h *Handlers) signUp(w http.ResponseWriter, r *http.Request) error {
	var req SignUpRequest
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	req.Email = normEmail(req.Email)
	fields := map[string]string{}
	if !validEmail(req.Email) {
		fields["email"] = "invalid_email"
	}
	if utf8.RuneCountInString(req.Password) < MinPasswordLength {
		fields["password"] = "password_too_short"
	}
	if strings.TrimSpace(req.Name) == "" {
		fields["name"] = "required"
	}
	if strings.TrimSpace(req.Business.Name) == "" {
		fields["business.name"] = "required"
	}
	if len(fields) > 0 {
		return httpjson.Invalid(fields)
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var user sqlc.User
	var bizID uuid.UUID
	err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error {
		q := sqlc.New(tx)
		user, err = q.CreateUser(ctx, sqlc.CreateUserParams{Email: req.Email, Name: strings.TrimSpace(req.Name), PasswordHash: &hash, Locale: locale(req.Locale)})
		if err != nil {
			if dbx.IsUniqueViolation(err) {
				return httpjson.Conflict("email_taken", "an account with this email already exists")
			}
			return err
		}
		bizID, err = CreateBusiness(ctx, tx, user.ID, NewBusiness{
			Name: req.Business.Name, Sells: req.Business.Sells, TeamSize: req.Business.TeamSize,
			RevenueBand: req.Business.RevenueBand, Locale: user.Locale,
		})
		if err != nil {
			return err
		}
		if err := toolleads.MarkConverted(ctx, tx, user.Email, user.ID); err != nil {
			return err
		}
		return h.sendToken(ctx, tx, user, "verify_email", 24*time.Hour)
	})
	if err != nil {
		return err
	}
	if err := h.startSession(w, r, user.ID); err != nil {
		return err
	}
	httpjson.Created(w, map[string]any{"user": publicUser(user, false), "business_id": bizID})
	return nil
}

// NewBusiness is the input for CreateBusiness.
type NewBusiness struct {
	Name, Sells, TeamSize, RevenueBand, Locale string
}

// CreateBusiness creates a business owned by userID and seeds it through the
// registered business hooks (chart of accounts, taxes, warehouse, ...).
func CreateBusiness(ctx context.Context, tx pgx.Tx, userID uuid.UUID, nb NewBusiness) (uuid.UUID, error) {
	q := sqlc.New(tx)
	biz, err := q.CreateBusiness(ctx, sqlc.CreateBusinessParams{
		Name: strings.TrimSpace(nb.Name), Sells: nb.Sells, TeamSize: nb.TeamSize, RevenueBand: nb.RevenueBand,
		Locale: locale(nb.Locale), CreatedBy: &userID,
	})
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := q.CreateMembership(ctx, sqlc.CreateMembershipParams{BusinessID: biz.ID, UserID: userID, Role: "owner"}); err != nil {
		return uuid.Nil, err
	}
	if err := app.RunBusinessHooks(ctx, tx, biz.ID); err != nil {
		return uuid.Nil, err
	}
	return biz.ID, nil
}

// sendToken issues a single-use token and queues the matching email.
func (h *Handlers) sendToken(ctx context.Context, tx pgx.Tx, u sqlc.User, purpose string, ttl time.Duration) error {
	plain, hash, err := auth.GenerateToken()
	if err != nil {
		return err
	}
	if err := sqlc.New(tx).CreateAuthToken(ctx, sqlc.CreateAuthTokenParams{
		UserID: u.ID, Purpose: purpose, Email: u.Email, TokenHash: hash, ExpiresAt: time.Now().Add(ttl),
	}); err != nil {
		return err
	}
	path := map[string]string{"verify_email": "/auth/verify", "magic_link": "/auth/magic", "reset_password": "/auth/reset"}[purpose]
	url := fmt.Sprintf("%s%s?token=%s", h.d.Cfg.AppBaseURL, path, plain)
	rendered, err := email.Render(purpose, u.Locale, map[string]any{"Name": u.Name, "URL": url}, "")
	if err != nil {
		return err
	}
	return h.d.SendEmail(ctx, tx, email.Message{
		Sender: email.SenderAuth, To: []string{u.Email}, Subject: rendered.Subject, HTML: rendered.HTML, Text: rendered.Text,
		MessageID: purpose + "-" + uuid.NewString(),
	})
}

func (h *Handlers) startSession(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	token, sess, err := h.sessions.Issue(r.Context(), userID, app.ClientIP(r), r.UserAgent())
	if err != nil {
		return err
	}
	h.sessions.SetCookie(w, token, sess.ExpiresAt)
	return nil
}

func (h *Handlers) signIn(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	bad := httpjson.NewError(http.StatusUnauthorized, "invalid_credentials", "email or password is wrong")
	u, err := sqlc.New(h.d.Pool).GetUserByEmail(r.Context(), normEmail(req.Email))
	if err != nil || u.PasswordHash == nil {
		_, _ = auth.VerifyPassword(req.Password, dummyHash)
		if err != nil && !dbx.IsNoRows(err) {
			return err
		}
		return bad
	}
	ok, err := auth.VerifyPassword(req.Password, *u.PasswordHash)
	if err != nil || !ok {
		return bad
	}
	if err := h.startSession(w, r, u.ID); err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"user": publicUser(u, h.d.Cfg.IsAdmin(u.Email))})
	return nil
}

func (h *Handlers) requestMagicLink(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	u, err := sqlc.New(h.d.Pool).GetUserByEmail(ctx, normEmail(req.Email))
	if err == nil {
		err = dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return h.sendToken(ctx, tx, u, "magic_link", 15*time.Minute) })
		if err != nil {
			return err
		}
	} else if !dbx.IsNoRows(err) {
		return err
	}
	// Same answer whether or not the account exists.
	httpjson.OK(w, map[string]bool{"sent": true})
	return nil
}

func (h *Handlers) consume(r *http.Request, purpose string) (uuid.UUID, error) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password,omitempty"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return uuid.Nil, err
	}
	hash, err := auth.HashToken(req.Token)
	if err != nil {
		return uuid.Nil, httpjson.BadRequest("invalid_token", "this link is invalid or has expired")
	}
	row, err := sqlc.New(h.d.Pool).ConsumeAuthToken(r.Context(), sqlc.ConsumeAuthTokenParams{TokenHash: hash, Purpose: purpose})
	if err != nil {
		if dbx.IsNoRows(err) {
			return uuid.Nil, httpjson.BadRequest("invalid_token", "this link is invalid or has expired")
		}
		return uuid.Nil, err
	}
	if purpose == "reset_password" {
		if utf8.RuneCountInString(req.Password) < MinPasswordLength {
			return uuid.Nil, httpjson.Invalid(map[string]string{"password": "password_too_short"})
		}
		ph, err := auth.HashPassword(req.Password)
		if err != nil {
			return uuid.Nil, err
		}
		if err := sqlc.New(h.d.Pool).SetUserPassword(r.Context(), sqlc.SetUserPasswordParams{ID: row.UserID, PasswordHash: &ph}); err != nil {
			return uuid.Nil, err
		}
		if err := h.sessions.RevokeAllForUser(r.Context(), row.UserID); err != nil {
			return uuid.Nil, err
		}
	}
	// Any emailed link proves the address.
	if err := sqlc.New(h.d.Pool).MarkEmailVerified(r.Context(), row.UserID); err != nil {
		return uuid.Nil, err
	}
	return row.UserID, nil
}

func (h *Handlers) consumeMagicLink(w http.ResponseWriter, r *http.Request) error {
	uid, err := h.consume(r, "magic_link")
	if err != nil {
		return err
	}
	if err := h.startSession(w, r, uid); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *Handlers) verifyEmail(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.consume(r, "verify_email"); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *Handlers) resetPassword(w http.ResponseWriter, r *http.Request) error {
	uid, err := h.consume(r, "reset_password")
	if err != nil {
		return err
	}
	if err := h.startSession(w, r, uid); err != nil {
		return err
	}
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

func (h *Handlers) forgotPassword(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	u, err := sqlc.New(h.d.Pool).GetUserByEmail(ctx, normEmail(req.Email))
	if err == nil {
		if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return h.sendToken(ctx, tx, u, "reset_password", time.Hour) }); err != nil {
			return err
		}
	} else if !dbx.IsNoRows(err) {
		return err
	}
	httpjson.OK(w, map[string]bool{"sent": true})
	return nil
}

func (h *Handlers) resendVerification(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	uid, _ := auth.UserIDFromContext(ctx)
	u, err := sqlc.New(h.d.Pool).GetUser(ctx, uid)
	if err != nil {
		return err
	}
	if u.EmailVerifiedAt == nil {
		if err := dbx.WithTx(ctx, h.d.Pool, func(tx pgx.Tx) error { return h.sendToken(ctx, tx, u, "verify_email", 24*time.Hour) }); err != nil {
			return err
		}
	}
	httpjson.OK(w, map[string]bool{"sent": true})
	return nil
}

func (h *Handlers) signOut(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(auth.SessionCookieName); err == nil {
		if s, err := h.sessions.Lookup(r.Context(), c.Value); err == nil {
			_ = h.sessions.Revoke(r.Context(), s.ID)
		}
	}
	h.sessions.ClearCookie(w)
	httpjson.OK(w, map[string]bool{"ok": true})
	return nil
}

// User is the public shape of a user.
type User struct {
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email"`
	Name          string    `json:"name"`
	Locale        string    `json:"locale"`
	EmailVerified bool      `json:"email_verified"`
	IsAdmin       bool      `json:"is_admin"`
}

func publicUser(u sqlc.User, admin bool) User {
	return User{ID: u.ID, Email: u.Email, Name: u.Name, Locale: u.Locale, EmailVerified: u.EmailVerifiedAt != nil, IsAdmin: admin}
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	uid, _ := auth.UserIDFromContext(ctx)
	q := sqlc.New(h.d.Pool)
	u, err := q.GetUser(ctx, uid)
	if err != nil {
		return err
	}
	biz, err := q.ListMyBusinesses(ctx, uid)
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"user": publicUser(u, h.d.Cfg.IsAdmin(u.Email)), "businesses": biz})
	return nil
}

func (h *Handlers) updateMe(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name   string `json:"name"`
		Locale string `json:"locale"`
	}
	if err := httpjson.Decode(r, &req); err != nil {
		return err
	}
	uid, _ := auth.UserIDFromContext(r.Context())
	u, err := sqlc.New(h.d.Pool).UpdateUserProfile(r.Context(), sqlc.UpdateUserProfileParams{ID: uid, Name: strings.TrimSpace(req.Name), Locale: locale(req.Locale)})
	if err != nil {
		return err
	}
	httpjson.OK(w, map[string]any{"user": publicUser(u, h.d.Cfg.IsAdmin(u.Email))})
	return nil
}
