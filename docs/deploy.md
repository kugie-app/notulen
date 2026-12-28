# Deploying the hosted Notulen

Backend: one Docker image (`apps/api/Dockerfile`) run as two Coolify apps:

| Coolify resource | Role |
|---|---|
| `notulen-postgres` | Postgres 16, `wal_level=logical` (Electric needs logical replication) |
| `notulen-electric` | ElectricSQL, internal only; the API proxies shapes at `/api/v1/businesses/{id}/shapes/{table}` |
| `notulen-api` | `NOTULEN_PROCESS=api`, `https://api.notulen.id`, migrates on start |
| `notulen-worker` | `NOTULEN_PROCESS=worker` (River jobs: email, exports, schedules) |

Releasing: push a `v*` tag. `.github/workflows/release-backend.yml` builds for arm64, pushes to ECR (`notulen-api`) over OIDC, triggers Coolify over a private network, and waits until `GET /healthz` reports the tag.

Frontend: `apps/web` is a static SPA on Cloudflare Workers (`apps/web/wrangler.jsonc`), connected to GitHub from the Cloudflare dashboard. Build env: `VITE_API_URL=https://api.notulen.id`. Route `app.notulen.id`.

Environment the API reads: see `apps/api/internal/config/config.go` and `.env.example`. Production secrets live only in Coolify.

## Free document tools

The tools on notulen.id send leads to `/api/v1/public/tool-leads` through the site's Worker. Set `TURNSTILE_SECRET_KEY` (the secret of the site's Turnstile widget) on `notulen-api` to turn this on. Without it, or with one of Cloudflare's test secrets, the API answers 503 `tool_leads_unavailable`. The widget must use the action `tool_lead` on a hostname in `TURNSTILE_HOSTNAMES` (default `notulen.id`). `SITE_BASE_URL` (default `https://notulen.id`) is where unsubscribe links open.

The worker needs none of these. Every day at 03:00 WIB it deletes emailed files (`tool-files/` in the bucket) older than 7 days and leads with no contact for 12 months. Deleted leads remain in database backups until those expire. Changing `SESSION_SECRET` breaks unsubscribe links already sent.

## Backups

With `BACKUP_ENABLED=true` on the worker, the whole database is dumped to object storage every night at 02:00 WIB, under `BACKUP_PREFIX` (default `platform-backups/YYYY/MM/DD/`). A run missed while the worker was down happens when it is back. The newest backup of each of the last 14 days and 8 weeks is kept.

- **Check:** `GET /readyz` reports `checks.backup` as `ok`, `stale` (older than 26 hours) or `none`. The "Backup check" workflow fails when production is not `ok`.
- **Back up now:** `notulen backup`, with the worker's environment.
- **Restore:** download a dump and restore it into an empty database, then point the API and worker at it:

  ```sh
  createdb notulen_restored
  pg_restore --no-owner --no-privileges --exit-on-error --dbname=notulen_restored notulen-....dump
  ```

Attachments are not in the dump. They stay in the same bucket.
