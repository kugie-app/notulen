// Package httpjson holds the small JSON helpers every handler uses, so error
// bodies look the same across the API: {"error": {"code": "...", "message": "..."}}.
package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MaxBody caps a JSON request body. Imports use multipart and their own limit.
const MaxBody = 2 << 20

// Error is a typed API error. Codes are stable, snake_case and safe to show
// as i18n keys in the web app.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError builds an *Error.
func NewError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

// Common errors.
var (
	ErrNotFound     = NewError(http.StatusNotFound, "not_found", "not found")
	ErrForbidden    = NewError(http.StatusForbidden, "forbidden", "you do not have access to this")
	ErrUnauthorized = NewError(http.StatusUnauthorized, "unauthenticated", "sign in first")
)

// Invalid returns a 422 validation error with per-field messages.
func Invalid(fields map[string]string) *Error {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	return &Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Message: "invalid input: " + strings.Join(keys, ", "), Fields: fields}
}

// Conflict returns a 409 with a code.
func Conflict(code, msg string) *Error { return NewError(http.StatusConflict, code, msg) }

// BadRequest returns a 400 with a code.
func BadRequest(code, msg string) *Error { return NewError(http.StatusBadRequest, code, msg) }

// Decode reads a JSON body into v, rejecting unknown fields and oversized bodies.
func Decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, MaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return BadRequest("bad_json", fmt.Sprintf("could not read request body: %v", err))
	}
	return nil
}

// Write sends v as JSON with status.
func Write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// OK sends 200 with v.
func OK(w http.ResponseWriter, v any) { Write(w, http.StatusOK, v) }

// Created sends 201 with v.
func Created(w http.ResponseWriter, v any) { Write(w, http.StatusCreated, v) }

// Fail writes err. *Error values keep their status; anything else is a 500
// whose details are not leaked to the client.
func Fail(w http.ResponseWriter, err error) {
	var e *Error
	if errors.As(err, &e) {
		Write(w, e.Status, map[string]any{"error": e})
		return
	}
	Write(w, http.StatusInternalServerError, map[string]any{"error": Error{Code: "internal", Message: "something went wrong"}})
}

// Handler adapts a func returning an error into an http.HandlerFunc. Non-API
// errors are logged by the caller-supplied hook.
type Handler func(w http.ResponseWriter, r *http.Request) error

// OnInternal is called with unexpected errors before a 500 is written.
var OnInternal = func(r *http.Request, err error) {}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		var e *Error
		if !errors.As(err, &e) {
			OnInternal(r, err)
		}
		Fail(w, err)
	}
}

// Prefix puts a prefix before the field names of a validation error, so a
// batch can say which row failed: "name" becomes "contacts.3.name". An error
// without fields gets the row in its message; any other error is returned
// as it is.
func Prefix(err error, prefix string) error {
	var he *Error
	if !errors.As(err, &he) {
		return err
	}
	out := *he
	if len(he.Fields) == 0 {
		out.Message = strings.TrimSuffix(prefix, ".") + ": " + he.Message
		return &out
	}
	out.Fields = make(map[string]string, len(he.Fields))
	for k, v := range he.Fields {
		out.Fields[prefix+k] = v
	}
	return &out
}
