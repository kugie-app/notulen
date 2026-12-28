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

type fakeLeads struct{ refused []string }

func (l *fakeLeads) EmailRefused(_ context.Context, id string) error {
	l.refused = append(l.refused, id)
	return nil
}

func TestToolLeadEmail(t *testing.T) {
	const to = "visitor@example.com"
	from := email.FromAddress{Email: "a@example.com"}
	run := func(sendErr error) (*fakeLeads, *fakeLog, error) {
		m, err := email.New(fakeTransport{sendErr}, from, from)
		if err != nil {
			t.Fatal(err)
		}
		leads, log := &fakeLeads{}, &fakeLog{}
		w := &SendEmailWorker{Mailer: m, Log: log, ToolLeads: leads}
		return leads, log, w.Work(t.Context(), &river.Job[SendEmailArgs]{
			JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 8},
			Args:   SendEmailArgs{Message: email.Message{Sender: email.SenderNotifications, To: []string{to}}, ToolLeadID: "lead"},
		})
	}
	var cancel *river.JobCancelError

	leads, log, err := run(&infobip.RejectedError{Messages: []infobip.MessageReceipt{{To: to, Status: infobip.DeliveryStatus{Name: "REJECTED_X"}}}})
	if !errors.As(err, &cancel) || len(leads.refused) != 1 || leads.refused[0] != "lead" || len(log.failed) != 0 {
		t.Fatalf("refused: %v %+v %+v", err, leads, log)
	}
	if strings.Contains(err.Error(), to) || !strings.Contains(err.Error(), "REJECTED_X") {
		t.Fatalf("error to be logged: %v", err)
	}
	leads, _, err = run(errors.New("smtp: 451 try later " + to))
	if err == nil || errors.As(err, &cancel) || len(leads.refused) != 0 || strings.Contains(err.Error(), to) {
		t.Fatalf("transient: %v %+v", err, leads)
	}
	if leads, _, err = run(nil); err != nil || len(leads.refused) != 0 {
		t.Fatalf("sent: %v %+v", err, leads)
	}
}
