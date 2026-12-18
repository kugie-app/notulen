package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ctxKey is unexported so other packages can't collide with our context keys.
// They go through the With/From helpers below instead.
type ctxKey int

const (
	keySession ctxKey = iota + 1
)

// ErrNoSession is returned by FromContext when no session has been attached
// (i.e. the Authenticate middleware was not mounted, or it ran in optional
// mode and the request was anonymous).
var ErrNoSession = errors.New("auth: no session in context")

// WithSession returns a new context with sess attached. Used by the
// Authenticate middleware and by tests.
func WithSession(ctx context.Context, sess Session) context.Context {
	return context.WithValue(ctx, keySession, sess)
}

// FromContext returns the Session attached by Authenticate, or ErrNoSession.
func FromContext(ctx context.Context) (Session, error) {
	v, ok := ctx.Value(keySession).(Session)
	if !ok {
		return Session{}, ErrNoSession
	}
	return v, nil
}

// UserIDFromContext is the most common shorthand: the user ID of the
// authenticated user, or uuid.Nil + ErrNoSession when anonymous.
func UserIDFromContext(ctx context.Context) (uuid.UUID, error) {
	s, err := FromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return s.UserID, nil
}
