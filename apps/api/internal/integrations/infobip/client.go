package infobip

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/sony/gobreaker/v2"
)

// Config configures a Client. BaseURL and APIKey are required.
type Config struct {
	BaseURL string // e.g. https://abcdef.api.infobip.com
	APIKey  string // value of the `Authorization: App <key>` header

	// Optional — sane defaults applied if zero.
	HTTPClient     *http.Client
	Logger         *slog.Logger
	MaxAttempts    int           // total attempts including the first; default 3
	BaseRetryDelay time.Duration // default 250ms; doubles each retry, jittered
	MaxRetryDelay  time.Duration // default 5s
}

// Client is a thread-safe HTTP client for Infobip's email API. It implements
// the Sender interface defined in this package.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
	log     *slog.Logger
	maxAttempts int
	baseDelay   time.Duration
	maxDelay    time.Duration
	breaker     *gobreaker.CircuitBreaker[*SendResponse]
}

// New constructs a Client. It returns an error if required config is missing.
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, fmt.Errorf("infobip.New: BaseURL is required")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("infobip.New: APIKey is required")
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	maxAttempts := cfg.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	baseDelay := cfg.BaseRetryDelay
	if baseDelay <= 0 {
		baseDelay = 250 * time.Millisecond
	}
	maxDelay := cfg.MaxRetryDelay
	if maxDelay <= 0 {
		maxDelay = 5 * time.Second
	}

	breaker := gobreaker.NewCircuitBreaker[*SendResponse](gobreaker.Settings{
		Name:        "infobip-email",
		MaxRequests: 3, // allowed in half-open
		Interval:    60 * time.Second,
		Timeout:     30 * time.Second, // open → half-open
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			// trip after 5 consecutive failures or >50% failure rate over >=10 calls
			return counts.ConsecutiveFailures >= 5 ||
				(counts.Requests >= 10 && counts.TotalFailures*2 > counts.Requests)
		},
		OnStateChange: func(name string, from, to gobreaker.State) {
			log.Warn("infobip circuit breaker state change",
				"name", name, "from", from.String(), "to", to.String())
		},
	})

	return &Client{
		baseURL:     strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:      cfg.APIKey,
		http:        httpClient,
		log:         log,
		maxAttempts: maxAttempts,
		baseDelay:   baseDelay,
		maxDelay:    maxDelay,
		breaker:     breaker,
	}, nil
}

// Send delivers req to Infobip's POST /email/3/send endpoint. It retries on
// transient failures (network, 5xx) with exponential backoff + jitter, and is
// short-circuited by a circuit breaker when Infobip is sustained-down.
func (c *Client) Send(ctx context.Context, req SendRequest) (*SendResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	resp, err := c.breaker.Execute(func() (*SendResponse, error) {
		return c.sendWithRetry(ctx, req)
	})
	if err != nil {
		if errors.Is(err, gobreaker.ErrOpenState) {
			return nil, ErrCircuitOpen
		}
		return nil, err
	}
	// Outside the breaker: a refused recipient doesn't mean Infobip is down.
	if err := rejected(resp); err != nil {
		var re *RejectedError
		errors.As(err, &re)
		c.log.Error("infobip rejected message", "message_id", req.MessageID, "status", re.Messages[0].Status.Name,
			"description", re.Messages[0].Status.Description, "recipients", len(re.Messages))
		return resp, err
	}
	return resp, nil
}

func (c *Client) sendWithRetry(ctx context.Context, req SendRequest) (*SendResponse, error) {
	var lastErr error
	for attempt := 1; attempt <= c.maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		resp, err := c.sendOnce(ctx, req)
		if err == nil {
			if attempt > 1 {
				c.log.Info("infobip send recovered after retry",
					"message_id", req.MessageID, "attempt", attempt)
			}
			return resp, nil
		}

		lastErr = err
		if !IsRetryable(err) {
			return nil, err
		}
		if attempt == c.maxAttempts {
			break
		}

		delay := c.backoff(attempt)
		c.log.Warn("infobip send transient failure — retrying",
			"message_id", req.MessageID, "attempt", attempt, "delay", delay, "err", err)

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, fmt.Errorf("infobip: exhausted %d attempts: %w", c.maxAttempts, lastErr)
}

func (c *Client) backoff(attempt int) time.Duration {
	// exponential: base * 2^(attempt-1), then ±25% jitter, capped at maxDelay
	d := c.baseDelay << (attempt - 1)
	if d > c.maxDelay {
		d = c.maxDelay
	}
	jitter := time.Duration(rand.Int64N(int64(d) / 2)) //nolint:gosec // not crypto
	return d - d/4 + jitter
}

func (c *Client) sendOnce(ctx context.Context, req SendRequest) (*SendResponse, error) {
	body, contentType, err := buildMultipart(req)
	if err != nil {
		return nil, fmt.Errorf("infobip: build multipart: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/email/3/send", body)
	if err != nil {
		return nil, fmt.Errorf("infobip: new request: %w", err)
	}
	httpReq.Header.Set("Authorization", "App "+c.apiKey)
	httpReq.Header.Set("Content-Type", contentType)
	httpReq.Header.Set("Accept", "application/json")

	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()

	respBody, _ := io.ReadAll(httpResp.Body)
	if httpResp.StatusCode >= 200 && httpResp.StatusCode < 300 {
		var parsed SendResponse
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return nil, fmt.Errorf("infobip: decode response: %w", err)
		}
		return &parsed, nil
	}
	return nil, &APIError{Status: httpResp.StatusCode, Body: string(respBody)}
}

// buildMultipart constructs the multipart/form-data body Infobip's email API
// expects. Each To/CC/BCC becomes a separate form field repeat.
func buildMultipart(req SendRequest) (io.Reader, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	write := func(field, value string) error {
		if value == "" {
			return nil
		}
		return mw.WriteField(field, value)
	}
	writeAll := func(field string, values []string) error {
		for _, v := range values {
			if err := write(field, v); err != nil {
				return err
			}
		}
		return nil
	}

	if err := write("from", req.From); err != nil {
		return nil, "", err
	}
	if err := writeAll("to", req.To); err != nil {
		return nil, "", err
	}
	if err := writeAll("cc", req.CC); err != nil {
		return nil, "", err
	}
	if err := writeAll("bcc", req.BCC); err != nil {
		return nil, "", err
	}
	if err := write("subject", req.Subject); err != nil {
		return nil, "", err
	}
	if err := write("html", req.HTML); err != nil {
		return nil, "", err
	}
	if err := write("text", req.Text); err != nil {
		return nil, "", err
	}
	if err := write("replyTo", req.ReplyTo); err != nil {
		return nil, "", err
	}
	if err := write("messageId", req.MessageID); err != nil {
		return nil, "", err
	}
	for _, a := range req.Attachments {
		fw, err := mw.CreateFormFile("attachment", a.FileName)
		if err != nil {
			return nil, "", err
		}
		if _, err := fw.Write(a.Content); err != nil {
			return nil, "", err
		}
	}

	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return &buf, mw.FormDataContentType(), nil
}
