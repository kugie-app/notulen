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
  - `app.OnWorker(func(d *app.Deps){ jobs.Register(&MyWorker{...}) })` for River workers; `jobs.RegisterDaily` for a job at a time of day (it survives restarts and catches up), `jobs.RegisterPeriodic` for a short interval.
  - Add the package to `internal/modules/modules.go` (blank import).
- **Handlers** are `httpjson.Handler(func(w, r) error)`. Return `*httpjson.Error` values (`httpjson.Invalid(map[field]code)`, `Conflict`, `ErrNotFound`, `ErrForbidden`) for client errors; anything else becomes a logged 500. Error codes are snake_case and double as i18n keys in the web app.
- **Tenancy**: `tenancy.From(ctx)` gives the business, user, role and grants. Guard routes with `tenancy.Require(tenancy.ModSales, tenancy.Create)`. Every query filters on `business_id`. Never trust an ID from the request without scoping it to the business.
- **Attachments**: files go through `/attachments` with an `entity`, guarded by that entity's module in `attachmentModules` (`internal/businesses/attachments.go`). Add a new entity there first; unknown ones are refused.
- **Lock date**: any create/edit/void of a dated document calls `tenancy.CheckLockDate(ctx, date)` first.
- **Audit**: every create/update/delete/post/void calls `audit.Record(ctx, tx, audit.Entry{...})` inside the same transaction.
- **Transactions**: `dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {...})`. Services take `dbx.Querier` so they compose inside one transaction.
- **SQL**: sqlc for CRUD (`internal/db/queries/<module>.sql`, then `make sqlc`; output in `internal/db/sqlc`, never edit it). Hand-written pgx is fine for dynamic and report queries.
- **Migrations**: goose files in `internal/db/migrations`. Numbering ranges per module so parallel work never collides:
  - 00001 platform, 00100 ledger, 00200 contacts and tax master, 00300 items and inventory, 00400 sales, 00500 purchases, 00600 bank and expenses, 00700 fixed assets, 00800 tax outputs (VAT periods, withholding slips), 00900 plans, email log and MCP, 01000 imports and backups, 01300 free document tool leads.
  - Within a range, use the next free number (00401, 00402...). Always write a `-- +goose Down`.
- **Document numbers**: `numbering.Next(ctx, tx, businessID, "sales_invoice", date)` gives e.g. `INV/2026/12/0007`. Add new doc types to `numbering.Prefixes`.

## Plans, customer email and MCP (apps/api)

- **Plans** (`internal/plans`, PRO-2005): never check `b.Plan` or `b.IsPro()` in feature code. Call `plans.For(d.Cfg, b)` and read `StorageBytes`, `MCPWrite`, `WhiteLabel`, `CustomDomain`, `SenderDomain`. Refuse a Pro feature with `plans.ErrProRequired(msg)` (402 `pro_required`). A Pro plan past `plan_until` counts as Free at once; the daily `plan_expiry` River job writes the downgrade and emails the owner 7 days ahead.
- **Customer email** (`internal/emailx`, PRO-2007): invoices, reminders, receipts and statements go through `emailx.SendCustomerEmail(ctx, tx, d, b, emailx.CustomerEmail{Kind, Entity, EntityID, Message}, attachments...)`. It enforces the daily cap (2 x paying clients in the last year, at least 20, same on Free and Pro, WIB day; over the cap returns 402 `email_limit_reached`), writes `email_log`, sets From to the business's verified sender domain on Pro, queues the River job and audits a `send`. Render the body with `email.Render(key, b.Locale, data, app.Footer(b))`. Account email (verify, magic link, reset, invite, plan notices) uses `d.SendEmail` and is never counted or blocked. Sales may replace the paying-client counter with `plans.SetPayingClients`.
- **MCP tools** (`internal/mcp`, PRO-2006): a module exposes tools to AI agents in `init()`:

  ```go
  app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{
      Name: "list_invoices", Description: "...",
      Module: tenancy.ModSales, Action: tenancy.View, // permission the caller needs
      Write: false,                                     // true = Pro only
  }, func(ctx context.Context, d *app.Deps, in listInvoicesIn) (any, error) { ... }))
  ```

  `In` is a struct with `json` and `jsonschema:"description"` tags (amounts as decimal strings, dates as YYYY-MM-DD strings). `tenancy.From(ctx)` is the token's business and user with `Agent` set, so `audit.Record` writes `actor_type='agent'`. Write tools do what the HTTP handler does: own transaction, `tenancy.CheckLockDate`, `audit.Record`. Share the logic with the handler (see `ledger.PostManual`). Return `*httpjson.Error` for anything the agent should read. See `ledger/mcp_tools.go`.

## Money and ledger rules (non-negotiable)

- Dates in request bodies use `datex.Date` (JSON "YYYY-MM-DD").
- Amounts are `numeric(20,2)` in Postgres and `decimal.Decimal` (shopspring) in Go. **Never float64.** Quantities are `numeric(20,4)`. JSON amounts are strings.
- Every document that affects the books posts through `ledger.Post` / `ledger.Repost(ctx, tx, ledger.Entry{SourceType, SourceID, SourceNumber, Date, Lines})`. Accounts come from `ledger.Mapped(ctx, tx, "ar")` (mapping keys in `ledger/seed.go`), or from the document line's chosen account.
- Editing a posted document = `ledger.Repost` (reverses the old entry, posts the new one). Voiding = `ledger.ReverseSource`. Never update or delete `journal_lines` (a trigger forbids it). Entries must balance (Go check and a deferred DB trigger).
- Put `ContactID` on AR/AP lines so ageing and contact ledgers work.
- Tax maths lives in `internal/tax` (pure functions, unit-tested): DPP, PPN 11/12 for transaction code 04, PPh withholding, rounding (DJP amounts are whole rupiah, truncated in Coretax XML).

## Domain APIs (call these, don't re-implement them)

- **Tax maths**: resolve tax ids with `tax.Rates(ctx, tx, ids, date)` (or `tax.GroupTaxIDs` for a tax group), build a `tax.Input` (lines with qty, unit price, discount, taxes; `PricesIncludeTax`; `TransactionCode` "01".."10"), `tax.Validate(in)` then `tax.Calculate(in)`. Use the returned line `DPP`/`PPN`/`Total` and document `Taxes` (per tax: base, other base, amount) as-is on the document and in the Coretax XML; never recompute. Rules are in the `internal/tax/calc.go` package comment (truncate to whole rupiah per line; code 04 = DPP nilai lain 11/12; PPh per document). Tax accounts: `tax.SalesAccount` / `tax.PurchaseAccount(ctx, tx, sqlc.Tax)`.
- **Stock**: inside the document's transaction call `inventory.Receive(ctx, tx, inventory.ReceiveInput{...})`, `cost, err := inventory.Issue(ctx, tx, inventory.IssueInput{...})` and, before re-saving or voiding, `inventory.ReverseSource(ctx, tx, sourceType, sourceID)`. Quantities are in the item's base unit (`items.ToBaseQty`). These never post to the ledger: post COGS/GRNI yourself with the returned cost and `items.InventoryAccount` / `items.COGSAccount` / `items.IncomeAccount`. Only items with `items.IsStocked(item)` move stock. Errors `insufficient_stock` and `stock_already_used` are 409s to show to the user.
- **Contacts**: `contacts.Get(ctx, q, businessID, id)` for defaults (transaction type/code, prices include tax, payment terms, AR/AP override) and `contacts.GetBalance` for AR/AP. Put `ContactID` on AR/AP lines.
- **Action center ("Perlu tindakan", `GET /actions`)**: register a source in `init()` with `app.RegisterActionSource(name, func(ctx context.Context, q dbx.Querier) ([]app.Action, error))`. It runs per request for the business in `tenancy.From(ctx)` and must only read. Give each `app.Action` a stable `Key` (snooze and dismiss are stored per key in `action_states`, e.g. `"sales_overdue"` or `"bank_unmatched:<account id>"`), a `Kind` (i18n key), Indonesian `Title`/`Detail`, `Tone` (negative, warning, neutral), button `Label`, `Priority` (10 overdue money, 20 bank, 30 housekeeping, 50 reminders), `Module` (callers without view on it don't see it) and optionally `Count`, `Amount`, `DueDate`, `Path`. Registering an existing name replaces it: `receivables_overdue` and `payables_overdue` are ledger-based fallbacks (FIFO ageing of AR/AP per contact, 30 days when the contact has no terms); sales and purchases should register document-based sources under those names.
- **Cash and bank** (`internal/banking`): `banking.BankAccount(ctx, q, id, field)` validates a cash/bank account. Payments that land in a bank account need nothing else: reconciliation matches any live journal line on the account (same amount within 3 days, or the document's `source_number` in the statement text). Never store reconciliation state on journal lines; links live in `bank_statement_matches` and `bank_reconciliation_lines`. The ledger reversal hook enforces that for every module (see "Reversal hooks").
- **PPh on purchases**: withheld either on the bill (a tax on its lines) or when paying (`Allocation.Withholdings` on a payment). Both write `purchase_withholdings`; `payment_id` is set for the second kind. What a payment settles on a bill is `amount + discount + withheld`. The slip is dated by the document that withheld.
- **New columns** need a default when `NOT NULL`: restoring an older data export leaves out columns it does not have.
- **Expenses** (`internal/expenses`): `expenses.Save(ctx, tx, nil, expenses.Input{...})` creates and posts an expense (source_type `expense`); PPh withheld is in `expense_withholdings` (kind, object code, base, rate, amount, slip number/date) for the e-Bupot export.
- **Approvals** (`internal/approvals`): steps (`head`, `finance`, `owner`) for any document that needs sign-off. `approvals.Open(ctx, tx, approvals.Request{Entity, EntityID, DepartmentID, SubmittedBy, Total, Tiers})` starts them (false = nobody has to approve), `Decide` records a decision on the waiting step, and the view `approval_waiting` says who may act on it. Nobody approves their own request; an owner may act on any step. Decisions are allowed by the step, not by the module permission.
- **Reimbursements** (`internal/reimbursements`): approval posts Dr expense / Cr `employee_payable` (source_type `reimbursement`); a payment posts Dr `employee_payable` / Cr bank, one per person (`reimbursement_payment`). The Employee role has only the `reimbursements` module and sees only its own requests, so these tables are not synced to the browser. Uploads for a document type with its own access rules go through `app.GuardFiles`.
- **Purchase requests** (`internal/purchaserequests`): a request for goods or services with its own approval limits. The last approval creates the purchase order with the same number; nothing is posted until the bill is. An order made this way can't go above the approved total or change supplier (`internal/purchases/orders.go`). Orders that purchasing staff create directly need no approval. Like reimbursements, requests are not synced to the browser, and agents can draft them but never send or decide.
- **Budgets** (`internal/budgets`): a monthly limit per department and category that stays in force until changed. Spent = posted reimbursements, billed orders from requests, and direct expenses that name a department; reserved = requests waiting for approval and approved orders not billed yet; a request counts in the month it was sent. Over budget never blocks: it adds the owner as an approver (`over_budget_owner`). Requesters see only within or over, never the amounts. Bills without a request are not counted.
- **Approval reminders** (`internal/approvals/remind.go`): a daily job emails each approver one digest of what has waited for 2 days, once per step. Off with `remind_approvers`.
- **Free document tools** (`internal/toolleads`): the marketing site's tools post an email address, company and the finished files to `/api/v1/public/tool-leads`; admins read the leads at `/admin/tool-leads`. Not business-scoped, never synced. Anyone can type anyone's address there, so nothing the visitor typed may reach the email's subject, body or file names, and neither documents, addresses nor request bodies are logged. Emailed files live under `tool-files/` for 7 days, leads for 12 months after the last contact (daily job). In production the tools are on only when `TURNSTILE_SECRET_KEY` is set.
- **Sales and receivables**: invoice balances come from the `sales_invoice_credits` view (posted payment lines, deposit applications, returns). Record customer money with `sales.SavePayment(ctx, tx, &sales.Payment{...})`, never with a raw journal. When bank reconciliation matches a bank line to a customer's "Saya sudah bayar" claim, call `sales.SettleClaim(ctx, d, tx, claimID, bankAccountID, date, amount)`: it records the payment, accepts the claim and queues the receipt email. A claim alone never posts. Use `sales.OpenInvoices` / `sales.ARAgeing` for receivable ageing.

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

Notulen is designed from Kugie's own research notes (Linear docs), public regulations (DJP/PMK), and public file formats. Never copy code, wording, layouts or assets from any other product, and never name other accounting products anywhere in the repo (code, comments, identifiers, strings, docs or commit messages).

## Secrets

Never commit tokens, keys or `.env` files. Production secrets live only in Coolify env.
