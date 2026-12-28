// Package turnstile checks Cloudflare Turnstile tokens on public forms, so a
// script can't make Notulen email someone over and over.
package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultURL is Cloudflare's siteverify endpoint.
const DefaultURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// ErrFailed means the token was missing, expired, rejected, or solved on
// another site or form.
var ErrFailed = errors.New("turnstile: verification failed")

var client = &http.Client{Timeout: 10 * time.Second}

// Verifier checks tokens. The zero value refuses every token.
type Verifier struct {
	// Secret is the widget's secret key.
	Secret string
	// Hostnames are the sites the widget may have been solved on.
	Hostnames []string
	// Action is what the widget on this form was rendered with.
	Action string
	// AnySite skips the hostname and action checks. Only for Cloudflare's
	// public test secrets in development, which answer with their own.
	AnySite bool
	// URL overrides DefaultURL (tests).
	URL string
}

// IsTestSecret reports whether secret is one of Cloudflare's published test
// secrets (always passes, always fails, token already spent). They protect nothing.
func IsTestSecret(secret string) bool {
	switch secret {
	case "1x0000000000000000000000000000000AA", "2x0000000000000000000000000000000AA", "3x0000000000000000000000000000000AA":
		return true
	}
	return false
}

// Verify returns nil when the token is valid for this form, ErrFailed when it
// is not, and another error when Cloudflare could not be asked. Callers must
// treat every error as a refusal.
func (v Verifier) Verify(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if v.Secret == "" || token == "" || len(token) > 2048 {
		return ErrFailed
	}
	endpoint := v.URL
	if endpoint == "" {
		endpoint = DefaultURL
	}
	form := url.Values{"secret": {v.Secret}, "response": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("turnstile: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Success  bool     `json:"success"`
		Hostname string   `json:"hostname"`
		Action   string   `json:"action"`
		Errors   []string `json:"error-codes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return fmt.Errorf("turnstile: status %d: decode: %w", res.StatusCode, err)
	}
	if !out.Success {
		for _, code := range out.Errors {
			// Our side is wrong, not the visitor's.
			if code == "missing-input-secret" || code == "invalid-input-secret" || code == "internal-error" {
				return fmt.Errorf("turnstile: siteverify answered %s", code)
			}
		}
		return ErrFailed
	}
	if v.AnySite {
		return nil
	}
	if out.Action != v.Action {
		return ErrFailed
	}
	for _, h := range v.Hostnames {
		if h = strings.TrimSpace(h); h != "" && strings.EqualFold(h, out.Hostname) {
			return nil
		}
	}
	return ErrFailed
}
