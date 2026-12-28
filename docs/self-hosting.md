# Self-hosting Notulen

Notulen is AGPL-3.0. You can run it yourself. You need:

- **PostgreSQL 16+** with `wal_level=logical` (ElectricSQL reads the replication stream)
- **ElectricSQL** (`electricsql/electric`), pointed at the same database, reachable only by the API
- **The Notulen image** (`apps/api/Dockerfile`), run twice: `NOTULEN_PROCESS=api` and `NOTULEN_PROCESS=worker`
- **S3-compatible storage** (Cloudflare R2, AWS S3, MinIO, RustFS) for attachments and exports
- **Email**: Infobip (`INFOBIP_*`) or any SMTP server (`SMTP_*`)
- **The web app**: `pnpm --filter @notulen/web build` with `VITE_API_URL` set, served as a static SPA (any static host; `index.html` fallback for unknown paths)

Minimum environment for the API and worker:

```sh
ENV=production
APP_BASE_URL=https://app.example.com
API_BASE_URL=https://api.example.com
DATABASE_URL=postgres://user:pass@db:5432/notulen
ELECTRIC_URL=http://electric:3000
ELECTRIC_SECRET=...            # same value as Electric's ELECTRIC_SECRET
SESSION_SECRET=...             # 32+ random characters
S3_ENDPOINT=... S3_ACCESS_KEY=... S3_SECRET_KEY=... S3_BUCKET=...
INFOBIP_BASE_URL=... INFOBIP_API_KEY=...   # or SMTP_HOST/PORT/USER/PASS
ADMIN_EMAILS=you@example.com   # can switch businesses to Pro in /admin
```

The API applies database migrations at start (`MIGRATE_ON_START=true`); you can also run them with `NOTULEN_PROCESS=migrate`. The web app and API must share a parent domain (e.g. `app.example.com` and `api.example.com`) so the session cookie works.

The endpoints for the free document tools on Notulen's own marketing site (`/api/v1/public/tool-leads`) are off unless you set `TURNSTILE_SECRET_KEY`. You don't need them.

See `.env.example` for every option and `docker-compose.yml` for a working local stack.
