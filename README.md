# MLRun AI

International AI image & video generation platform (English UI, USD pricing, prepaid credits shared between website and Open API).

Single repository with four independently runnable projects plus shared database migrations and docs:

| Directory | Stack | Port (local) | Responsibility |
| --- | --- | --- | --- |
| `user-api` | Go 1.24 + Gin + pgx/v5 + JWT + MinIO SDK | 8080 | Auth, user website API, Open API `/open/v1`, task queue & worker, provider adapters, wallet/ledger (sole writer), internal API `/internal`, signed file download `/api/files` |
| `admin-api` | Go 1.24 + Gin + pgx/v5 + JWT | 8081 | Admin login, dashboard, users, suppliers, channels, models/versions/bindings/pricing, settings, tasks resolve, ledger, audit logs (sole writer of config tables) |
| `user-web` | Vue 3 + Vite + TypeScript + Pinia + Element Plus | 5173 | User website (dark studio theme) |
| `admin-web` | Vue 3 + Vite + TypeScript + Pinia + Element Plus | 5174 | Admin console (light dense UI) |
| `migrations` | PostgreSQL 16 SQL | — | Numbered SQL migrations for schema, catalog, settings and routing |
| `docs` | Markdown | — | `01` requirements, `02` architecture, `03` database, `04` API contract, `05` page prototypes |

## Architecture summary

- **Shared PostgreSQL 16** database `mlrunai` used by both Go services. Write ownership is split: `user-api` owns accounts' auth data, wallets, ledger, projects/assets, API keys, tasks and events; `admin-api` owns suppliers/channels/models/pricing/settings/audit and calls `user-api` `/internal/*` (with `X-Internal-Token`) for user status/role changes, credit grants/adjustments and resolving `verifying` tasks.
- **Unified accounts** (`users.role` = `user | admin | super_admin`). Separate JWTs: user (`aud=user`, 7 days) and admin (`aud=admin`, 12 hours), signed with different secrets.
- **Money** is stored as integer micro-USD (1 USD = 1,000,000 micros); UI displays 2 decimals. Every wallet mutation locks `wallets` inside a transaction and appends an immutable `ledger_entries` row (`grant | freeze | settle | refund | adjust`).
- **Async tasks**: task creation validates the model `param_schema`, picks a binding (enabled binding → enabled channel → active supplier), prices `base + matching price rules`, checks concurrency limits and idempotency, freezes credits, then enqueues. A worker polls PostgreSQL (`FOR UPDATE SKIP LOCKED`) and executes through pluggable provider adapters:
  - `openai_images` (sync) — `POST {base_url}/images/generations`
  - `google_gemini` (sync) — `POST {base_url}/v1beta/models/{upstream_model_id}:generateContent?key=...`
  - `happywan` / `magi2` (async submit + poll, configurable `extra_config.submit_path` / `poll_path`)
  - Explicit provider rejection → task `failed` and automatic refund. Network/timeout/unknown result → task `verifying` (no automatic refund; admin resolves with refund or write-off).
- **Supplier API keys** are encrypted with AES-256-GCM (key derived from `CONFIG_ENCRYPTION_KEY` via SHA-256) and only returned masked.
- **Storage**: `STORAGE_DRIVER=local` (filesystem, default) or `s3` (MinIO/S3). Downloads use HMAC-signed URLs `/api/files/:assetId?exp=&sig=`.
- **Seed catalog** contains 6 model templates (Google Imagen/Gemini Image, OpenAI GPT Image/DALL-E 3, Happywan, Magi-2) with demo pricing. No suppliers/channels/bindings are seeded — an admin creates them, after which models become `available=true`.

## Supplier routing

Create one channel per supplier in **Channels**. Its enable switch, priority, timeout and per-worker concurrency limit apply across all attached versions. In **Models**, add a binding for each route on the same version. Set the upstream model ID and a weight from 1 to 10,000 (default 100).

Only enabled bindings on enabled channels with active suppliers qualify. The highest binding priority wins, then the highest channel priority. Within that group, weights of 70 and 30 give approximately 70% and 30% of new tasks over time. A supplier’s share is the sum of its active routes. Lower tiers take over when higher tiers have no eligible routes. Timeouts and failures do not trigger duplicate paid submissions.

For an existing database, run `psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/003_binding_weight.sql` before upgrading either API. Review tied routes before rollout. Existing bindings now split traffic equally when both priorities match.

## Prerequisites

- Docker (PostgreSQL container; MinIO optional with `--profile s3`)
- Go 1.24+
- Node.js 22 and npm on your `PATH`. If you use nvm, run `nvm install 22` once and `nvm use 22` in each new shell.
- Optional: `RESEND_API_KEY` for real verification emails. Without it, in `APP_ENV=development` verification/reset codes are returned in API responses (`dev_verification_code` / `dev_code`) and can be shown by the frontends.

## Quick start (local)

Run the commands below from the repository root. Start each server in a separate terminal.

1. Copy env file and adjust secrets if needed:

   ```bash
   cp .env.example .env
   cp .env.example user-api/.env
   cp .env.example admin-api/.env
   ```

2. Start PostgreSQL (runs `migrations/*.sql` on first initialization):

   ```bash
   docker compose up -d postgres
   ```

   To re-initialize from scratch: `docker compose down -v && docker compose up -d postgres` (this wipes local data).

3. Run backends (each reads its own `.env` and process env):

   ```bash
   cd user-api && go run ./cmd/server        # :8080, also bootstraps super admin from ADMIN_EMAIL/ADMIN_PASSWORD
   cd admin-api && go run ./cmd/server       # :8081
   ```

   Default bootstrap admin from `.env.example`: `admin@mlrunai.local` / `Admin12345!` — change these for anything beyond local development.

4. Run frontends (Node 22):

   ```bash
   npm --prefix user-web ci && npm --prefix user-web run dev     # http://localhost:5173 (proxies /api -> 8080)
   npm --prefix admin-web ci && npm --prefix admin-web run dev    # http://localhost:5174 (proxies /api -> 8081)
   ```

## First-run walkthrough

1. Open admin-web (`:5174`), log in with the bootstrap super admin.
2. **Suppliers**: create a supplier (protocol `openai_images` / `google_gemini` / `happywan` / `magi2`, base URL, API key). Keys are stored encrypted; editing with an empty key keeps the existing one.
3. **Channels**: create a channel under the supplier.
4. **Models**: open a model version → add a binding to that channel with the upstream model id. Once binding + channel + supplier are enabled/active, the version becomes available to users.
5. Register a user in user-web (`:5173`), verify email with the dev code, then in admin-web **Users** grant credits (USD amount → micros).
6. Generate an image/video in the studio or via the Open API (create an API key in user-web Developer page).

## Testing

Start PostgreSQL and install both frontend dependency sets as shown above. Run these checks from the repository root.

```bash
# create test databases if missing
docker compose exec -T postgres psql -U mlrunai -d mlrunai -tAc "SELECT 1 FROM pg_database WHERE datname='mlrunai_test'" | grep -q 1 || docker compose exec -T postgres createdb -U mlrunai mlrunai_test
docker compose exec -T postgres psql -U mlrunai -d mlrunai -tAc "SELECT 1 FROM pg_database WHERE datname='mlrunai_admin_test'" | grep -q 1 || docker compose exec -T postgres createdb -U mlrunai mlrunai_admin_test

(cd user-api  && TEST_DATABASE_URL="postgres://mlrunai:mlrunai@localhost:5432/mlrunai_test?sslmode=disable" go test ./...)
(cd admin-api && TEST_DATABASE_URL="postgres://mlrunai:mlrunai@localhost:5432/mlrunai_admin_test?sslmode=disable" go test ./...)
npm --prefix user-web test
npm --prefix admin-web test
```

Backend integration tests reset their own test database schema (`mlrunai_test` / `mlrunai_admin_test`) and use fake upstream servers (`httptest`), so they never touch the development database or real providers.

Full cross-service acceptance (builds both backends, resets a dedicated `mlrunai_e2e` database, starts both APIs with a fake upstream provider and exercises register/verify, admin catalog, credits, pricing rules, image + async video tasks, refunds, verifying/resolve, Open API keys, ledger and isolation):

```bash
node scripts/e2e.mjs
```

The script writes logs to `/tmp/mlrunai-e2e/`.

## Environment variables

See [`.env.example`](./.env.example). Highlights:

- `DATABASE_URL`, `CONFIG_ENCRYPTION_KEY`, `INTERNAL_API_TOKEN`, `USER_API_INTERNAL_URL`
- `USER_JWT_SECRET`, `ADMIN_JWT_SECRET`, `ASSET_SIGNING_SECRET`, `PUBLIC_BASE_URL`, `FRONTEND_BASE_URL`
- `RESEND_API_KEY`, `MAIL_FROM`, `APP_ENV`
- `ADMIN_EMAIL`, `ADMIN_PASSWORD` (bootstrap super admin)
- `STORAGE_DRIVER=local|s3`, `LOCAL_STORAGE_DIR`, `S3_*`
- Worker tuning: `WORKER_ENABLED`, `WORKER_POLL_MS`, `TASK_POLL_INTERVAL_SECONDS`, `TASK_MAX_POLL_ATTEMPTS`

## Known limitations (phase 1)

- Online top-up/payment is out of scope; credits are granted manually by admins.
- Real provider credentials (OpenAI / Google) and happywan / magi-2 upstream API documentation are not yet integrated; adapters implement the documented protocols and are exercised against fake upstream servers in tests. Upstream model IDs are configured per binding in admin-web.
- Video protocol request/response shapes follow `docs/04-接口设计说明书.md` section 8 (`submit_path` / `poll_path` configurable per supplier `extra_config`); adjust the adapter if the provider documentation differs when it arrives.
- OpenAI-compatible `/v1` facade, webhooks, external URL upload and multi-level folders are deferred (see `docs/01-需求分析说明书.md` §13).
- Rate limiting is in-process (single instance). For horizontal scaling, switch to a shared store and multiple workers.

## Docs

- [01 - Requirements](./docs/01-需求分析说明书.md)
- [02 - High-level design](./docs/02-概要设计说明书.md)
- [03 - Database design](./docs/03-数据库设计说明书.md)
- [04 - API contract](./docs/04-接口设计说明书.md)
- [05 - Page prototypes](./docs/05-页面原型说明.md)
