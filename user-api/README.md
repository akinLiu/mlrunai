# user-api

Go 1.24 + Gin + pgx/v5 service for MLRun AI: authentication, user website API, Open API `/open/v1`, task queue worker, provider adapters, wallet/ledger, internal API for admin-api, signed file download and storage (local or S3/MinIO).

## Run

```bash
cp ../.env.example .env
go run ./cmd/server          # :8080; bootstraps super admin from ADMIN_EMAIL/ADMIN_PASSWORD
```

Environment variables are documented in `../.env.example`; a local `.env` in this directory is loaded as fallback and process env always wins. Set `DISABLE_WORKER=1` to run HTTP only.

## Test

```bash
go test ./...                                                     # unit tests
TEST_DATABASE_URL="postgres://mlrunai:mlrunai@localhost:5432/mlrunai_test?sslmode=disable" go test ./...
```

Integration tests in `internal/integration` reset the schema of `TEST_DATABASE_URL` by applying `../migrations/001_init.sql`, `002_seed.sql` and `003_binding_weight.sql`, and use in-process `httptest` fake upstream providers (OpenAI images, Gemini, async video). They never touch the development database.

## Layout

- `cmd/server` — entry point (HTTP server, bootstrap admin, worker lifecycle)
- `internal/config` — env/`.env` loading
- `internal/service` — business logic (auth, projects/folders/tags/assets, catalog, tasks, wallet, api keys)
- `internal/worker` — PostgreSQL-queue worker (`FOR UPDATE SKIP LOCKED`) and settlement
- `internal/provider` — protocol adapters: `openai_images`, `google_gemini`, `happywan`, `magi2`
- `internal/httpapi` — Gin router, middleware, handlers (`public`, `auth`, `web`, `open`, `internal`, signed files)
- `internal/storage`, `internal/mailer`, `internal/secure`, `internal/pricing`, `internal/ratelimit`, `internal/database`

Supplier API keys are decrypted with AES-256-GCM using a key derived from `CONFIG_ENCRYPTION_KEY` (SHA-256); ciphertext format is `base64(nonce(12) || sealed)`, shared with admin-api.
