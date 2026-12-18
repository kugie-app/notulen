// Package app holds the dependencies shared by every module and the small
// hook registries modules use to plug into business creation and routing
// without importing each other.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/kugie-app/notulen/apps/api/internal/config"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/jobs"
	"github.com/kugie-app/notulen/apps/api/internal/storage"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Deps is passed to every module's Routes function.
type Deps struct {
	Pool  *pgxpool.Pool
	Log   *slog.Logger
	Cfg   *config.Config
	Jobs  *jobs.Client     // nil in unit tests; Enqueue then becomes a no-op
	Files *storage.Client  // nil when object storage isn't configured
}

// Enqueue inserts a job inside tx so it only runs if tx commits.
func (d *Deps) Enqueue(ctx context.Context, tx pgx.Tx, args river.JobArgs) error {
	if d.Jobs == nil {
		return nil
	}
	_, err := d.Jobs.InsertTx(ctx, tx, args, nil)
	return err
}

// SendEmail queues an email inside tx.
func (d *Deps) SendEmail(ctx context.Context, tx pgx.Tx, msg email.Message, attachments ...jobs.AttachmentRef) error {
	return d.Enqueue(ctx, tx, jobs.SendEmailArgs{Message: msg, AttachmentKeys: attachments})
}

// Footer returns the "made with Notulen" line for businesses on Free, or ""
// on Pro (white label, PRO-2005).
func Footer(b tenancy.Business) string {
	if b.IsPro() {
		return ""
	}
	if b.Locale == "en" {
		return "Made with Notulen · notulen.id"
	}
	return "Dibuat dengan Notulen · notulen.id"
}

// BusinessHook runs inside the transaction that creates a business, to seed
// module defaults (chart of accounts, tax codes, a default warehouse...).
type BusinessHook func(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error

var businessHooks []namedHook

type namedHook struct {
	name string
	fn   BusinessHook
}

// OnBusinessCreated registers a seeding hook. Hooks run in registration order.
func OnBusinessCreated(name string, fn BusinessHook) {
	businessHooks = append(businessHooks, namedHook{name, fn})
}

// RunBusinessHooks runs every registered hook.
func RunBusinessHooks(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	for _, h := range businessHooks {
		if err := h.fn(ctx, q, businessID); err != nil {
			return &hookError{h.name, err}
		}
	}
	return nil
}

type hookError struct {
	name string
	err  error
}

func (e *hookError) Error() string { return "seed " + e.name + ": " + e.err.Error() }
func (e *hookError) Unwrap() error { return e.err }

// Module is a business-scoped feature area. Mount is called with a router
// already under /api/v1/businesses/{businessId}, behind auth and tenancy.
type Module struct {
	Name  string
	Mount func(r chi.Router, d *Deps)
	// Public routes (no session), mounted under /api/v1/public.
	Public func(r chi.Router, d *Deps)
	// User routes need a session but no business, mounted under /api/v1
	// (e.g. /me/portfolio).
	User func(r chi.Router, d *Deps)
}

var modules []Module

// Register adds a module. Called from cmd/api's module list.
func Register(m Module) { modules = append(modules, m) }

// Modules returns the registered modules.
func Modules() []Module { return modules }

// ClientIP returns the request's client IP without a port.
func ClientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 && !strings.Contains(ip[i:], "]") {
		ip = ip[:i]
	}
	return strings.Trim(ip, "[]")
}

var syncTables = map[string]bool{}

// SyncTable allows the browser to sync table through the shape proxy. The
// table must have a business_id column; the proxy always filters on it.
func SyncTable(names ...string) {
	for _, n := range names {
		syncTables[n] = true
	}
}

// IsSyncTable reports whether table may be synced.
func IsSyncTable(name string) bool { return syncTables[name] }

// SyncTables lists the allowed tables.
func SyncTables() []string {
	out := make([]string, 0, len(syncTables))
	for k := range syncTables {
		out = append(out, k)
	}
	return out
}

// WorkerSetup registers River workers for a module. It runs in the worker
// process only, with full deps.
type WorkerSetup func(d *Deps)

var workerSetups []WorkerSetup

// OnWorker registers a worker setup function.
func OnWorker(fn WorkerSetup) { workerSetups = append(workerSetups, fn) }

// RegisterWorkers runs every worker setup.
func RegisterWorkers(d *Deps) {
	for _, fn := range workerSetups {
		fn(d)
	}
}
