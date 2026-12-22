package jobs

import (
	"context"
	"errors"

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
