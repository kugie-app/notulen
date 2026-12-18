# Notulen: notes for coding agents

Notulen is an open-source (AGPL-3.0) Indonesian accounting app: double-entry books, PPN/PPh, Coretax-ready exports. The product spec lives in Linear project P-PRO-169 ("Notulen: Open-Source Indonesian Accounting") and its research documents. The design is the Paper file "Notulen".

## Layout

```
apps/api      Go API, worker and migrations (one binary: cmd/notulen {api|worker|migrate})
apps/web      React SPA (Vite, TanStack Router + Query/DB, Tailwind v4, Headless UI) for Cloudflare Workers
packages/ui   Notulen UI components ported from the Paper UI kit
packages/i18n Indonesian + English dictionaries
```

Local: `make up` (Postgres :5441 with logical replication, Electric :3010, Mailpit :8026, S3 :9010), `make migrate`, `make api`, `make worker`, `pnpm --filter @notulen/web dev`.

## API conventions (apps/api)

- **A module is a package under `internal/<name>`** that registers itself in `init()`:
  - `app.Register(app.Module{Name, Mount, Public})`. `Mount(r, d)` receives a chi router already under `/api/v1/businesses/{businessId}`, behind session auth and tenancy.
  - `app.OnBusinessCreated("name", fn)` seeds defaults when a business is created (runs inside the sign-up transaction).
  - `app.SyncTable("table")` + `shapes.TableModule["table"] = tenancy.ModX` exposes a table to the browser through the Electric proxy. **Only tables with a `business_id` column.**
  - `app.OnWorker(func(d *app.Deps){ jobs.Register(&MyWorker{...}) })` for River workers; `jobs.RegisterPeriodic` for schedules.
  - Add the package to `internal/modules/modules.go` (blank import).
- **Handlers** are `httpjson.Handler(func(w, r) error)`. Return `*httpjson.Error` values (`httpjson.Invalid(map[field]code)`, `Conflict`, `ErrNotFound`, `ErrForbidden`) for client errors; anything else becomes a logged 500. Error codes are snake_case and double as i18n keys in the web app.
- **Tenancy**: `tenancy.From(ctx)` gives the business, user, role and grants. Guard routes with `tenancy.Require(tenancy.ModSales, tenancy.Create)`. Every query filters on `business_id`. Never trust an ID from the request without scoping it to the business.
- **Lock date**: any create/edit/void of a dated document calls `tenancy.CheckLockDate(ctx, date)` first.
- **Audit**: every create/update/delete/post/void calls `audit.Record(ctx, tx, audit.Entry{...})` inside the same transaction.
- **Transactions**: `dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {...})`. Services take `dbx.Querier` so they compose inside one transaction.
- **SQL**: sqlc for CRUD (`internal/db/queries/<module>.sql`, then `make sqlc`; output in `internal/db/sqlc`, never edit it). Hand-written pgx is fine for dynamic and report queries.
- **Migrations**: goose files in `internal/db/migrations`. Numbering ranges per module so parallel work never collides:
  - 00001 platform, 00100 ledger, 00200 contacts and tax master, 00300 items and inventory, 00400 sales, 00500 purchases, 00600 bank and expenses, 00700 fixed assets, 00800 tax outputs (VAT periods, withholding slips), 00900 plans, email log and MCP, 01000 imports and backups.
  - Within a range, use the next free number (00401, 00402...). Always write a `-- +goose Down`.
- **Document numbers**: `numbering.Next(ctx, tx, businessID, "sales_invoice", date)` gives e.g. `INV/2026/12/0007`. Add new doc types to `numbering.Prefixes`.

## Money and ledger rules (non-negotiable)

- Dates in request bodies use `datex.Date` (JSON "YYYY-MM-DD").
- Amounts are `numeric(20,2)` in Postgres and `decimal.Decimal` (shopspring) in Go. **Never float64.** Quantities are `numeric(20,4)`. JSON amounts are strings.
- Every document that affects the books posts through `ledger.Post` / `ledger.Repost(ctx, tx, ledger.Entry{SourceType, SourceID, SourceNumber, Date, Lines})`. Accounts come from `ledger.Mapped(ctx, tx, "ar")` (mapping keys in `ledger/seed.go`), or from the document line's chosen account.
- Editing a posted document = `ledger.Repost` (reverses the old entry, posts the new one). Voiding = `ledger.ReverseSource`. Never update or delete `journal_lines` (a trigger forbids it). Entries must balance (Go check and a deferred DB trigger).
- Put `ContactID` on AR/AP lines so ageing and contact ledgers work.
- Tax maths lives in `internal/tax` (pure functions, unit-tested): DPP, PPN 11/12 for transaction code 04, PPh withholding, rounding (DJP amounts are whole rupiah, truncated in Coretax XML).

## Tests

- Money-critical logic is test-first against real Postgres: `testutil.DB(t)` + `testutil.Business(t, pool)` gives a fresh business with the default chart of accounts and a context carrying it. Tests never share rows, so no cleanup.
- Assert ledger effects with `testutil.Balance(t, pool, bizID, accountID)`.
- Every endpoint gets at least one integration test through `httptest` (see `internal/testutil`).
- `make test-go` must pass with `-race`.

## Web conventions (apps/web)

- Indonesian and English from day one: every user-facing string goes through `t('key')` from `@notulen/i18n`; add keys to both `id.ts` and `en.ts`. Code, routes and API fields are English.
- Components come from `@notulen/ui` (ported from Paper: Button, Badge, Card, InvoiceRow, LineItemRow, StatementLine, AppSidebar, ...). Tokens are CSS variables from Paper (`--color-ink`, `--color-surface`, Geist / Geist Mono). Amounts render in Geist Mono with `formatIDR`.
- Data: reads come from Electric-synced TanStack DB collections where a table is synced, otherwise TanStack Query. Writes go to the Go API with an `Idempotency-Key` header and optimistic updates. A failed save must be visible, never silent.
- Where things live (details in `apps/web/README.md`):
  - API client: `apps/web/src/lib/api.ts` (`api.get/post/put/patch/delete`, `biz(id, path)`, `ApiError`). CSRF and `Idempotency-Key` are handled there.
  - Query hooks and keys: `apps/web/src/lib/queries.ts`. Everything for one business sits under `['biz', id]`; ledger data under `['biz', id, 'ledger']`.
  - Electric collections: `apps/web/src/lib/collections.ts` (`businessCollections(id)`; add a table with `shapeCollection<Row>(id, 'table')` once the API's shape proxy syncs it).
  - Writes: `useSave` in `apps/web/src/lib/mutation.ts` (optimistic update, error toast with Retry that reuses the same idempotency key, 422 field errors returned as `fieldErrors`).
  - Sidebar: add an entry to `navGroups` in `apps/web/src/nav.ts` (route path, label key, icon, permission module). Entries without a `view` grant are hidden.
  - Permission checks: `can(grants, module, action)` from `apps/web/src/lib/grants.ts`.
- API error codes are translated as `error.<code>` keys; a new code needs both dictionaries.

## Clean-room rule

Notulen is designed from Kugie's own research notes (Linear docs), public regulations (DJP/PMK), and public file formats. Never copy code, wording, layouts or assets from any other accounting product, and never name competitor products anywhere in the repo.

## Secrets

Never commit tokens, keys or `.env` files. Production secrets live only in Coolify env.
