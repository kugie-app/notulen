package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/integrations/infobip"
)

type fakeTransport struct{ err error }

func (f fakeTransport) Send(context.Context, infobip.SendRequest) (*infobip.SendResponse, error) {
	return &infobip.SendResponse{}, f.err
}

type fakeLog struct {
	sent   int
	failed []string
}

func (l *fakeLog) Sent(context.Context, string, string) error { l.sent++; return nil }
func (l *fakeLog) Failed(_ context.Context, _, reason string) error {
	l.failed = append(l.failed, reason)
	return nil
}

func work(t *testing.T, sendErr error) (*fakeLog, error) {
	t.Helper()
	from := email.FromAddress{Email: "a@example.com"}
	m, err := email.New(fakeTransport{sendErr}, from, from)
	if err != nil {
		t.Fatal(err)
	}
	log := &fakeLog{}
	w := &SendEmailWorker{Mailer: m, Log: log}
	return log, w.Work(t.Context(), &river.Job[SendEmailArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 8},
		Args:   SendEmailArgs{Message: email.Message{Sender: email.SenderNotifications, To: []string{"x@example.com"}}, EmailLogID: "log"},
	})
}

func TestRejectedEmailFailsAtOnceWithoutRetry(t *testing.T) {
	log, err := work(t, &infobip.RejectedError{Messages: []infobip.MessageReceipt{
		{To: "x@example.com", Status: infobip.DeliveryStatus{Name: "REJECTED_X", Description: "Sender not allowed"}}}})
	var cancel *river.JobCancelError
	if !errors.As(err, &cancel) {
		t.Fatalf("err = %v, want a cancelled job", err)
	}
	if log.sent != 0 || len(log.failed) != 1 || !strings.Contains(log.failed[0], "Sender not allowed") {
		t.Fatalf("log = %+v", log)
	}
}

func TestTransientEmailErrorIsRetried(t *testing.T) {
	log, err := work(t, errors.New("timeout"))
	var cancel *river.JobCancelError
	if err == nil || errors.As(err, &cancel) {
		t.Fatalf("err = %v, want a plain error so River retries", err)
	}
	if log.sent != 0 || len(log.failed) != 0 {
		t.Fatalf("log = %+v", log)
	}
}
