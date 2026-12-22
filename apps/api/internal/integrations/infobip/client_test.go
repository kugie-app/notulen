package infobip

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSend_Success(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "App test-key" {
			t.Errorf("Authorization header = %q, want %q", r.Header.Get("Authorization"), "App test-key")
		}
		fields := parseMultipartFields(t, r)
		if got := fields["from"][0]; got != "Notulen <noreply@auth.notulen.id>" {
			t.Errorf("from = %q", got)
		}
		if got := fields["to"][0]; got != "user@example.com" {
			t.Errorf("to = %q", got)
		}
		if fields["messageId"][0] == "" {
			t.Error("messageId is empty")
		}
		if fields["html"][0] == "" {
			t.Error("html is empty")
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SendResponse{
			BulkID: "bulk-1",
			Messages: []MessageReceipt{{
				To:        "user@example.com",
				MessageID: fields["messageId"][0],
				Status:    DeliveryStatus{GroupID: 1, GroupName: "PENDING", ID: 26, Name: "PENDING_ACCEPTED", Description: "Message accepted"},
			}},
		})
	}))
	t.Cleanup(srv.Close)

	c := newTestClient(t, srv.URL)
	resp, err := c.Send(t.Context(), validRequest())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if resp.BulkID != "bulk-1" {
		t.Errorf("BulkID = %q", resp.BulkID)
	}
	if len(resp.Messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(resp.Messages))
	}
}

func TestSend_RejectedRecipientIsAnError(t *testing.T) {
	t.Parallel()
	for _, group := range []int{2, 4, 5} {
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			atomic.AddInt32(&calls, 1)
			_ = json.NewEncoder(w).Encode(SendResponse{Messages: []MessageReceipt{
				{To: "ok@example.com", Status: DeliveryStatus{GroupID: 1, Name: "PENDING_ACCEPTED"}},
				{To: "bad@example.com", Status: DeliveryStatus{GroupID: group, Name: "REJECTED_X", Description: "Sender not allowed"}},
			}})
		}))
		t.Cleanup(srv.Close)
		_, err := newTestClient(t, srv.URL).Send(t.Context(), validRequest())
		var re *RejectedError
		if !errors.As(err, &re) || len(re.Messages) != 1 || re.Messages[0].To != "bad@example.com" {
			t.Fatalf("group %d: err = %v", group, err)
		}
		if !strings.Contains(err.Error(), "Sender not allowed") {
			t.Errorf("error lacks the reason: %v", err)
		}
		if n := atomic.LoadInt32(&calls); n != 1 {
			t.Errorf("group %d: %d calls, want 1 (no retry)", group, n)
		}
	}
}

func TestSend_RetriesOn5xx(t *testing.T) {
	t.Parallel()

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Drain the body so the connection stays healthy across retries.
		_, _ = io.Copy(io.Discard, r.Body)
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			http.Error(w, "upstream is grumpy", http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(SendResponse{BulkID: "bulk-after-retry"})
	}))
	t.Cleanup(srv.Close)

	c := newTestClient(t, srv.URL)
	c.baseDelay = time.Millisecond // fast retries for tests
	c.maxDelay = 5 * time.Millisecond

	resp, err := c.Send(t.Context(), validRequest())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("server saw %d calls, want 3", got)
	}
	if resp.BulkID != "bulk-after-retry" {
		t.Errorf("BulkID = %q", resp.BulkID)
	}
}

func TestSend_DoesNotRetry4xx(t *testing.T) {
	t.Parallel()

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		atomic.AddInt32(&calls, 1)
		http.Error(w, "bad request", http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)

	c := newTestClient(t, srv.URL)
	c.baseDelay = time.Millisecond

	_, err := c.Send(t.Context(), validRequest())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 400 {
		t.Errorf("err = %v, want APIError(400)", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("server saw %d calls, want 1 (no retry on 4xx)", got)
	}
}

func TestSend_ValidationFailsFast(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("server was hit despite invalid request")
	}))
	t.Cleanup(srv.Close)

	c := newTestClient(t, srv.URL)
	_, err := c.Send(t.Context(), SendRequest{}) // empty: should fail validation
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}
}

func TestSend_RespectsContextCancel(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	c := newTestClient(t, srv.URL)
	c.baseDelay = 100 * time.Millisecond

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()

	_, err := c.Send(ctx, validRequest())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want context.DeadlineExceeded", err)
	}
}

// --- helpers ---

func newTestClient(t *testing.T, baseURL string) *Client {
	t.Helper()
	c, err := New(Config{BaseURL: baseURL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func validRequest() SendRequest {
	return SendRequest{
		From:      "Notulen <noreply@auth.notulen.id>",
		To:        []string{"user@example.com"},
		Subject:   "Verify your email",
		HTML:      "<p>Click here</p>",
		Text:      "Click here",
		MessageID: "test-idem-1",
	}
}

func parseMultipartFields(t *testing.T, r *http.Request) map[string][]string {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		t.Fatalf("not multipart: %v", err)
	}
	mr := multipart.NewReader(r.Body, params["boundary"])
	out := map[string][]string{}
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("NextPart: %v", err)
		}
		body, _ := io.ReadAll(p)
		out[p.FormName()] = append(out[p.FormName()], string(body))
	}
	return out
}
