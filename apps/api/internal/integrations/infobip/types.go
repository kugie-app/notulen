// Package infobip is the typed Go client for Infobip's transactional email
// API (and, later, WhatsApp Business). All transactional email in Notulen
// flows through this package.
//
// The package exposes a single Sender interface that the higher-level
// internal/email service depends on. Consumers should normally talk to
// internal/email rather than constructing infobip requests directly —
// internal/email picks the right From address for the request's audience
// (auth vs notifications) and lets us swap transports later if needed.
package infobip

import (
	"context"
	"strings"
)

// Sender is the minimal contract the higher-level email service depends on.
// Defined here so internal/email need not import infobip's full surface
// (and so we can fake it in tests without spinning up an HTTP server).
type Sender interface {
	Send(ctx context.Context, req SendRequest) (*SendResponse, error)
}

// SendRequest describes a single transactional email send.
//
// MessageID, when set, doubles as both the Infobip message-id header (used to
// correlate webhooks back to the send) AND the idempotency key — Infobip
// dedupes on it server-side, so a retried request with the same MessageID
// will not deliver twice.
type SendRequest struct {
	From      string   // RFC 5322 mailbox, e.g. `Notulen <noreply@auth.notulen.id>`
	To        []string // one or more recipients
	CC        []string
	BCC       []string
	Subject   string
	HTML      string // optional — at least one of HTML / Text must be set
	Text      string // optional — at least one of HTML / Text must be set
	ReplyTo   string // optional
	MessageID string // optional but strongly recommended — see note above
	Attachments []Attachment
}

// Attachment is a file sent with the email, e.g. an invoice PDF.
type Attachment struct {
	FileName    string
	ContentType string
	Content     []byte
}

// Validate returns an error if the request is missing fields the API rejects.
// We pre-validate to avoid burning a network round-trip on a guaranteed-400.
func (r SendRequest) Validate() error {
	if strings.TrimSpace(r.From) == "" {
		return errMissingField("from")
	}
	if len(r.To) == 0 {
		return errMissingField("to")
	}
	if strings.TrimSpace(r.Subject) == "" {
		return errMissingField("subject")
	}
	if strings.TrimSpace(r.HTML) == "" && strings.TrimSpace(r.Text) == "" {
		return errMissingField("html or text")
	}
	return nil
}

// SendResponse is Infobip's response payload. We keep the structure thin —
// callers usually only care about the per-recipient delivery status.
type SendResponse struct {
	BulkID   string           `json:"bulkId"`
	Messages []MessageReceipt `json:"messages"`
}

// MessageReceipt is one row of Infobip's per-recipient response.
type MessageReceipt struct {
	To        string         `json:"to"`
	MessageID string         `json:"messageId"`
	Status    DeliveryStatus `json:"status"`
}

// Infobip status groups that mean the message won't arrive. The others are
// 1 PENDING (accepted) and 3 DELIVERED.
const (
	groupUndeliverable = 2
	groupExpired       = 4
	groupRejected      = 5
)

// DeliveryStatus mirrors Infobip's status object.
type DeliveryStatus struct {
	GroupID     int    `json:"groupId"`
	GroupName   string `json:"groupName"`
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Action      string `json:"action,omitempty"`
}
