package jobs

import (
	"context"

	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/email"
)

// SendEmailArgs delivers one email. Attachments are referenced by object key
// so the job row stays small; the worker loads them from storage.
type SendEmailArgs struct {
	Message        email.Message `json:"message"`
	AttachmentKeys []AttachmentRef `json:"attachment_keys,omitempty"`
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
	return w.Mailer.Send(ctx, msg)
}
