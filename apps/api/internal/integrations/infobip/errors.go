package infobip

import (
	"errors"
	"fmt"
	"strings"
)

// ErrCircuitOpen is returned when the circuit breaker is open and we're
// short-circuiting calls without hitting Infobip.
var ErrCircuitOpen = errors.New("infobip: circuit breaker open")

// APIError is returned for non-2xx responses from Infobip. The raw body is
// preserved so the caller can log/inspect it.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("infobip: api returned %d: %s", e.Status, e.Body)
}

// RejectedError is returned when Infobip answered 2xx but refused one or more
// recipients. Sending again won't help, and would send twice to the
// recipients it did accept.
type RejectedError struct{ Messages []MessageReceipt }

func (e *RejectedError) Error() string {
	parts := make([]string, len(e.Messages))
	for i, m := range e.Messages {
		parts[i] = fmt.Sprintf("%s: %s (%s)", m.To, m.Status.Name, m.Status.Description)
	}
	return "infobip: message rejected: " + strings.Join(parts, "; ")
}

// rejected returns a *RejectedError for the recipients resp refused, or nil.
func rejected(resp *SendResponse) error {
	var bad []MessageReceipt
	for _, m := range resp.Messages {
		switch m.Status.GroupID {
		case groupUndeliverable, groupExpired, groupRejected:
			bad = append(bad, m)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return &RejectedError{Messages: bad}
}

// IsRetryable reports whether a given error is worth retrying. We retry on
// network failures and 5xx responses; 4xx responses are caller bugs and
// retrying won't help.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500
	}
	// Network / context errors get retried (context.Canceled is filtered by
	// the retry loop itself before we ever ask).
	return true
}

func errMissingField(name string) error {
	return fmt.Errorf("infobip: SendRequest missing required field: %s", name)
}
