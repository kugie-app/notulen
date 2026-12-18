// Package email sends Notulen's transactional mail. Production uses Infobip
// (two sender domains: auth.notulen.id for account security, and
// notifications.notulen.id for invoices, reminders and invites). Self-hosters
// and local development use SMTP (Mailpit in docker-compose).
package email

import (
	"context"
	"fmt"
	"strings"

	"github.com/kugie-app/notulen/apps/api/internal/integrations/infobip"
)

// Sender picks the outbound stream.
type Sender string

const (
	SenderAuth          Sender = "auth"
	SenderNotifications Sender = "notifications"
)

// FromAddress is a sender identity.
type FromAddress struct{ Email, Name string }

func (f FromAddress) String() string {
	if f.Name == "" {
		return f.Email
	}
	return fmt.Sprintf("%q <%s>", f.Name, f.Email)
}

// Attachment is a file on a message.
type Attachment = infobip.Attachment

// Message is one email.
type Message struct {
	Sender      Sender
	To          []string
	CC          []string
	Subject     string
	HTML        string
	Text        string
	ReplyTo     string
	// FromName overrides the display name (e.g. the business name on invoices).
	FromName    string
	// FromEmail overrides the address; only for Pro businesses with a verified domain.
	FromEmail   string
	MessageID   string
	Attachments []Attachment
}

// Transport delivers a fully addressed request.
type Transport interface {
	Send(ctx context.Context, req infobip.SendRequest) (*infobip.SendResponse, error)
}

// Service is safe for concurrent use.
type Service struct {
	transport Transport
	fromAuth  FromAddress
	fromNotif FromAddress
}

// New builds a Service.
func New(t Transport, fromAuth, fromNotif FromAddress) (*Service, error) {
	if t == nil {
		return nil, fmt.Errorf("email.New: transport is nil")
	}
	if strings.TrimSpace(fromAuth.Email) == "" || strings.TrimSpace(fromNotif.Email) == "" {
		return nil, fmt.Errorf("email.New: both from addresses are required")
	}
	return &Service{transport: t, fromAuth: fromAuth, fromNotif: fromNotif}, nil
}

// Send delivers msg.
func (s *Service) Send(ctx context.Context, msg Message) error {
	_, err := s.SendID(ctx, msg)
	return err
}

// SendID delivers msg and returns the provider's message id ("" when the
// transport doesn't report one).
func (s *Service) SendID(ctx context.Context, msg Message) (string, error) {
	var from FromAddress
	switch msg.Sender {
	case SenderAuth:
		from = s.fromAuth
	case SenderNotifications:
		from = s.fromNotif
	default:
		return "", fmt.Errorf("email: unknown sender %q", msg.Sender)
	}
	if msg.FromName != "" {
		from.Name = msg.FromName
	}
	if msg.FromEmail != "" {
		from.Email = msg.FromEmail
	}
	resp, err := s.transport.Send(ctx, infobip.SendRequest{
		From: from.String(), To: msg.To, CC: msg.CC, Subject: msg.Subject, HTML: msg.HTML,
		Text: msg.Text, ReplyTo: msg.ReplyTo, MessageID: msg.MessageID, Attachments: msg.Attachments,
	})
	if err != nil {
		return "", err
	}
	if resp != nil && len(resp.Messages) > 0 {
		return resp.Messages[0].MessageID, nil
	}
	return "", nil
}
