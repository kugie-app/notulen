# @notulen/web

The Notulen web app: a static React SPA (Vite 6, React 19, TanStack Router, Query and DB) served by Cloudflare Workers static assets. There is no server code here; everything talks to the Go API.

```sh
pnpm --filter @notulen/web dev        # http://localhost:5180
pnpm --filter @notulen/web build      # tsr generate, tsc, vite build → dist/
pnpm --filter @notulen/web deploy     # wrangler deploy (SPA fallback via not_found_handling)
```

Build-time env (see `.env.example`):

- `VITE_API_URL`: API origin, default `http://localhost:8080`. The API's `CORS_ORIGINS`/`APP_BASE_URL` must include this app's origin.
- `VITE_CONTACT_URL`: where "contact us for Pro" points (mailto or https). Empty hides the button.

## Layout

```
src/
  main.tsx              providers: I18n → Query → Toast → Router
  nav.ts                sidebar registry (navGroups)
  routes/               file-based routes (routeTree.gen.ts is generated and gitignored)
    auth/               sign-in, sign-up, magic, verify, forgot, reset
    invite.tsx          /invite?token=
    admin.tsx           staff console (user.is_admin)
    b/$businessId/      everything inside a business; route.tsx is the app shell
      accounting/       chart of accounts, account ledger, journals, opening balances, periods
      settings/         profile, invoice & brand, users, plan, account mapping, audit, agent, my account
      sales.tsx ...     "coming soon" placeholders for unbuilt modules
  components/           app-level pieces (AuthLayout, AccountDialog, JournalLinesEditor, Settings layout)
  lib/
    api.ts              fetch wrapper: CSRF, Idempotency-Key, ApiError
    queries.ts          query keys (qk) and hooks
    collections.ts      Electric-synced TanStack DB collections per business
    ledger.ts           account helpers, account pickers, sync-driven invalidation
    mutation.ts         useSave: the one way to write
    dashboard.ts        dashboard figures; TODO hooks for modules not built yet
```

Shared UI is in `packages/ui` (`@notulen/ui`), translations in `packages/i18n` (`@notulen/i18n`).

## Adding a screen for a module

1. **Route.** Replace the placeholder (e.g. `src/routes/b/$businessId/sales.tsx`) or add files under it (`sales/index.tsx`, `sales/$invoiceId.tsx`). Run `pnpm --filter @notulen/web exec tsr generate` (dev and build do it for you).
2. **Nav.** The entry is already in `src/nav.ts`; add one for new top-level screens. `module` hides it from members without a `view` grant.
3. **Strings.** Add keys to `packages/i18n/src/id.ts` and `en.ts` (same keys; `core.test.ts` checks). Never hard-code UI text. API error codes map to `error.<code>`.
4. **Reads.** Synced tables: add a collection in `lib/collections.ts` and read it with `useLiveQuery`. Computed endpoints (balances, reports): a hook in `lib/queries.ts` with a key under `['biz', id, ...]`.
5. **Writes.** Use `useSave` from `lib/mutation.ts`:

```ts
const save = useSave({
  mutationFn: (v: Invoice, ctx) => api.post(biz(businessId, '/invoices'), v, ctx), // ctx carries the idempotency key
  optimistic: { queryKey: () => qk.bizScope(businessId, 'invoices'), update: (old, v) => [...(old as Invoice[]), v] },
  invalidate: () => [['biz', businessId, 'ledger']],
  success: 'invoice.saved',
})
// save.mutate(v); show save.fieldErrors.<field> inline
```

A failed save rolls back the optimistic change and shows a toast that stays until dismissed, with Retry (same idempotency key, so a retry never double-posts). Leaving the page while one is open asks first.

6. **Permissions.** `can(business.grants, 'sales', 'create')` to show or hide actions; the API enforces them anyway.
7. **Dashboard.** If the module feeds the dashboard, fill in its hook in `lib/dashboard.ts`.

## Adding a report

Every report screen is one generic viewer (`src/components/ReportViewer.tsx`, route `reports/$reportKey.tsx`). It renders the API's `export.Report` JSON (columns typed `money|number|text|date`, rows with `kind`/`indent`/`bold`, totals), keeps the period and options in the URL, and downloads XLSX/CSV/PDF by calling the same endpoint with `?format=` and `lang` set to the UI locale. To add a report (for example, aged receivables for sales), add one entry to `REPORTS` in `src/lib/reportRegistry.ts`:

```ts
{
  key: 'aged-receivables',            // URL: /b/:id/reports/aged-receivables
  group: 'sales',                     // section on the reports index (REPORT_GROUPS)
  label: 'reports.agedReceivables',   // i18n keys in packages/i18n/src/modules/reports.ts
  description: 'reports.agedReceivables.desc',
  module: 'sales',                    // hidden without a view grant on this module
  endpoint: '/reports/aged-receivables',
  period: 'asOf',                     // 'range' (from,to) | 'asOf' (as_of) | 'year' | 'none'
  compare: false,                     // ?compare=previous_period|previous_year&compare_count=
  monthly: false,                     // ?columns=monthly
  showZero: false,                    // ?show_zero=1
  filters: [],                        // 'account' | 'item' | 'warehouse' pickers → ?account_id= etc.
}
```

No screen code is needed. If the endpoint answers its own JSON instead of an `export.Report`, give the entry an `adapt(json, ctx)` that builds a `Report` in the browser (see `adaptAssetRegister`). The screen uses the adapted JSON; downloads always come from the endpoint with `?format=xlsx|csv|pdf`, so the endpoint must support it (plain JSON keeps its own shape). Row and cell formatting lives in `src/lib/report.ts` and is unit tested.
