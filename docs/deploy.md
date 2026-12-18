# Deploying the hosted Notulen

Backend: one Docker image (`apps/api/Dockerfile`) run as two Coolify apps on kugie-prod-jakarta-1, project **Notulen**:

| Coolify resource | Role |
|---|---|
| `notulen-postgres` | Postgres 16, `wal_level=logical` (Electric needs logical replication) |
| `notulen-electric` | ElectricSQL, internal only; the API proxies shapes at `/api/v1/businesses/{id}/shapes/{table}` |
| `notulen-api` | `NOTULEN_PROCESS=api`, `https://api.notulen.id`, migrates on start |
| `notulen-worker` | `NOTULEN_PROCESS=worker` (River jobs: email, exports, schedules) |

Releasing: push a `v*` tag. `.github/workflows/release-backend.yml` builds for arm64, pushes to ECR (`notulen-api`) over OIDC, triggers Coolify over the tailnet, and waits until `GET /healthz` reports the tag.

Frontend: `apps/web` is a static SPA on Cloudflare Workers (`apps/web/wrangler.jsonc`), connected to GitHub from the Cloudflare dashboard. Build env: `VITE_API_URL=https://api.notulen.id`. Route `app.notulen.id`.

Environment the API reads: see `apps/api/internal/config/config.go` and `.env.example`. Production secrets live only in Coolify.
