// Package plans is the single place that says what Notulen Free and Notulen
// Pro allow (PRO-2005). Feature code asks plans instead of checking
// b.Plan or b.IsPro() itself, so a change to the offer is a change here.
//
//   - Free: unlimited users, the full bookkeeping core, "made with Notulen" on
//     invoices and emails, about 1 GB of uploads, MCP read only, customer
//     email sent from a Notulen domain.
//   - Pro (Rp149.000/month or Rp1.490.000/year per business, PPN included):
//     custom domain, email from the business's own domain, no Notulen
//     branding, 20 GB of uploads (PRO_STORAGE_BYTES), MCP read and write.
//   - When Pro ends: Free again. Files stay readable; uploads that would go
//     over the Free cap are refused (storage_full) until usage is under it.
//     Nothing is deleted.
//   - Both: a daily customer email cap of 2 x paying clients, floor 20 (PRO-2007).
//
// A Pro plan whose plan_until date has passed is treated as Free immediately
// (tenancy.Business.IsPro); the daily expiry job then also writes the
// downgrade to the row and reminds the owner 7 days ahead.
package plans

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Plan names as stored in businesses.plan.
const (
	Free = "free"
	Pro  = "pro"
)

// EmailDailyFloor is the minimum daily customer email cap, so a new business
// with no paying clients yet can still send.
const EmailDailyFloor = 20

// EmailsPerPayingClient multiplies paying clients into the daily cap.
const EmailsPerPayingClient = 2

// PayingClientWindow is how far back a client must have paid to count.
const PayingClientWindow = 365 * 24 * time.Hour

// Limits is what a business may do on its current plan.
type Limits struct {
	Plan         string `json:"plan"` // effective plan: an expired Pro is "free"
	StorageBytes int64  `json:"storage_bytes"`
	// EmailDailyFloor is the minimum of the daily customer email cap; the
	// actual cap depends on paying clients (see EmailDailyCap).
	EmailDailyFloor int  `json:"email_daily_floor"`
	MCPWrite        bool `json:"mcp_write"`
	WhiteLabel      bool `json:"white_label"`
	CustomDomain    bool `json:"custom_domain"`
	SenderDomain    bool `json:"sender_domain"`
}

// For returns the limits for b. cfg supplies the storage caps.
func For(cfg *config.Config, b tenancy.Business) Limits {
	if b.IsPro() {
		return Limits{Plan: Pro, StorageBytes: cfg.ProStorageBytes, EmailDailyFloor: EmailDailyFloor,
			MCPWrite: true, WhiteLabel: true, CustomDomain: true, SenderDomain: true}
	}
	return Limits{Plan: Free, StorageBytes: cfg.FreeStorageBytes, EmailDailyFloor: EmailDailyFloor}
}

// ErrProRequired is the 402 returned when a Pro feature is used on Free.
func ErrProRequired(msg string) *httpjson.Error {
	return httpjson.NewError(402, "pro_required", msg)
}

// ErrMCPWrite is returned by MCP write tools on Free.
var ErrMCPWrite = httpjson.NewError(402, "pro_required", "MCP write tools need Notulen Pro")

// Location is the business day boundary for daily caps and plan expiry (WIB).
var Location = time.FixedZone("WIB", 7*3600)

// Today returns the current date in WIB at 00:00 UTC, matching how DATE
// columns scan.
func Today(now time.Time) time.Time {
	y, m, d := now.In(Location).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// StartOfDay returns the instant the current WIB day began.
func StartOfDay(now time.Time) time.Time {
	y, m, d := now.In(Location).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, Location)
}

// PayingClientsFunc counts the distinct clients that paid the business since
// a given time. The default counts distinct contacts on credits to the
// receivable accounts in the ledger, which works before the sales module
// exists; sales may replace it with SetPayingClients.
type PayingClientsFunc func(ctx context.Context, q dbx.Querier, businessID uuid.UUID, since time.Time) (int, error)

var payingClients PayingClientsFunc = ledgerPayingClients

// SetPayingClients replaces the paying-client counter. Call from init().
func SetPayingClients(fn PayingClientsFunc) { payingClients = fn }

func ledgerPayingClients(ctx context.Context, q dbx.Querier, businessID uuid.UUID, since time.Time) (int, error) {
	var n int
	err := q.QueryRow(ctx, `
		SELECT count(DISTINCT l.contact_id)
		FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id
		JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND a.category = 'receivable' AND l.credit > 0
		  AND l.contact_id IS NOT NULL AND e.reversal_of IS NULL AND e.reversed_by IS NULL
		  AND e.date >= $2::date`, businessID, since).Scan(&n)
	return n, err
}

// EmailDailyCap returns how many customer emails the business may send today:
// two per paying client in the last year, at least EmailDailyFloor. The cap is
// the same on Free and Pro: it protects deliverability and each business's
// domain reputation.
func EmailDailyCap(ctx context.Context, q dbx.Querier, businessID uuid.UUID) (int, error) {
	n, err := payingClients(ctx, q, businessID, time.Now().Add(-PayingClientWindow))
	if err != nil {
		return 0, err
	}
	return max(EmailDailyFloor, EmailsPerPayingClient*n), nil
}
