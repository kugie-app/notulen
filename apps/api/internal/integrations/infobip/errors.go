package infobip

import (
	"errors"
	"fmt"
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
