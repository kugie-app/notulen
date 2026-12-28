package jobs

import (
	"context"
	"errors"
	"strings"

	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/integrations/infobip"
)

// SendEmailArgs delivers one email. Attachments are referenced by object key
// so the job row stays small; the worker loads them from storage.
type SendEmailArgs struct {
	Message        email.Message `json:"message"`
	AttachmentKeys []AttachmentRef `json:"attachment_keys,omitempty"`
	// EmailLogID links a customer email to its email_log row (PRO-2007) so
	// the worker can record the provider message id or the failure.
	EmailLogID string `json:"email_log_id,omitempty"`
	// ToolLeadID links a free-tool email to its lead, so the worker can record
	// that the provider refused the address.
	ToolLeadID string `json:"tool_lead_id,omitempty"`
}

// AttachmentRef points at an object in storage.
type AttachmentRef struct {
	Key, FileName, ContentType string
}

func (SendEmailArgs) Kind() string { return "send_email" }
func (SendEmailArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "email", MaxAttempts: 8}
}

// Loader fetches attachment bytes.
type Loader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// SendEmailWorker sends SendEmailArgs.
type SendEmailWorker struct {
	river.WorkerDefaults[SendEmailArgs]
	Mailer *email.Service
	Files  Loader
	// Log records the outcome of logged customer emails. Optional.
	Log EmailLogger
	// ToolLeads records refused free-tool emails. Optional.
	ToolLeads LeadRefuser
}

// LeadRefuser records that the provider refused a lead's address.
type LeadRefuser interface {
	EmailRefused(ctx context.Context, leadID string) error
}

// EmailLogger records the result of a customer email.
type EmailLogger interface {
	Sent(ctx context.Context, logID, providerMessageID string) error
	Failed(ctx context.Context, logID, reason string) error
}

func (w *SendEmailWorker) Work(ctx context.Context, job *river.Job[SendEmailArgs]) error {
	msg := job.Args.Message
	for _, a := range job.Args.AttachmentKeys {
		if w.Files == nil {
			break
		}
		b, err := w.Files.Get(ctx, a.Key)
		if err != nil {
			return err
		}
		msg.Attachments = append(msg.Attachments, email.Attachment{FileName: a.FileName, ContentType: a.ContentType, Content: b})
	}
	id, err := w.Mailer.SendID(ctx, msg)
	var refused *infobip.RejectedError
	if job.Args.ToolLeadID != "" && err != nil {
		isRefused := errors.As(err, &refused)
		// River logs job errors, and a visitor's address must not be logged.
		err = errors.New(redact(err.Error(), msg.To))
		if !isRefused {
			return err
		}
		if w.ToolLeads != nil {
			if lerr := w.ToolLeads.EmailRefused(ctx, job.Args.ToolLeadID); lerr != nil {
				return errors.Join(river.JobCancel(err), lerr)
			}
		}
		return river.JobCancel(err)
	}
	if errors.As(err, &refused) {
		// Final: another attempt would be refused again and would send twice
		// to any recipient that was accepted.
		if job.Args.EmailLogID != "" && w.Log != nil {
			if lerr := w.Log.Failed(ctx, job.Args.EmailLogID, err.Error()); lerr != nil {
				return errors.Join(river.JobCancel(err), lerr)
			}
		}
		return river.JobCancel(err)
	}
	if job.Args.EmailLogID != "" && w.Log != nil {
		if err != nil {
			if job.Attempt >= job.MaxAttempts {
				_ = w.Log.Failed(ctx, job.Args.EmailLogID, err.Error())
			}
			return err
		}
		return w.Log.Sent(ctx, job.Args.EmailLogID, id)
	}
	return err
}

func redact(s string, addresses []string) string {
	for _, a := range addresses {
		s = strings.ReplaceAll(s, a, "[address]")
	}
	return s
}
