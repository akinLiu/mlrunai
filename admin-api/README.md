# admin-api

Admin backend for the MLRun AI platform (Go 1.24, Gin, pgx/v5, raw SQL, JWT). It exposes the `/api/admin/*` contract from `docs/04-接口设计说明书.md` (section 7), reads the shared PostgreSQL schema (`migrations/001_init.sql`, `002_seed.sql`, `003_binding_weight.sql`), owns the config tables (suppliers, channels, models, versions, price rules, bindings, settings, audit logs) and proxies user/task mutations to `user-api`'s `/internal/*` API.

## Layout

- `cmd/server/main.go` — entrypoint: config, DB pool, router, graceful shutdown.
- `internal/config` — env-first config (optional `.env` in cwd).
- `internal/auth` — admin JWT (HS256, `aud=admin`, 12h).
- `internal/cryptoutil` — AES-256-GCM supplier key encryption + masking.
- `internal/internalclient` — `user-api` internal HTTP client (`X-Internal-Token`).
- `internal/db` — pgxpool setup.
- `internal/httpapi` — router, middleware (auth, CORS), envelope/validation helpers, handlers, audit writer.
- `internal/httpapi/*_test.go` — unit tests + integration tests (gated on `TEST_DATABASE_URL`).

## Configuration

Environment variables take precedence over `.env` (looked up in the working directory).

| Variable | Default | Notes |
| --- | --- | --- |
| `APP_ENV` | `development` | `development` = gin debug mode; `test` = silent test mode; any other value = gin release mode |
| `DATABASE_URL` | — | required PostgreSQL DSN |
| `ADMIN_API_PORT` | `8081` | listen port (1–65535) |
| `ADMIN_JWT_SECRET` | — | required, distinct from user-api secret |
| `CONFIG_ENCRYPTION_KEY` | — | required; AES key = SHA-256(key) |
| `INTERNAL_API_TOKEN` | — | required; sent to user-api as `X-Internal-Token` |
| `USER_API_INTERNAL_URL` | `http://localhost:8080` | user-api base URL |
| `FRONTEND_BASE_URL` | `http://localhost:5174` | allowed CORS origin |

## Run

```bash
cp ../.env.example .env   # then edit values
go run ./cmd/server
```

Health check: `GET /health`.

## Tests

```bash
go vet ./...
go build ./...
go test ./...                                   # unit tests; integration tests skip

# integration (needs the test DB; resets its public schema from ../migrations)
TEST_DATABASE_URL="postgres://mlrunai:mlrunai@localhost:5432/mlrunai_admin_test?sslmode=disable" \
  go test ./... -count=1
```

Integration tests run sequentially, drop/recreate `public`, apply `../migrations/001_init.sql`, `002_seed.sql` and `003_binding_weight.sql`, truncate + re-seed per test, and use an `httptest` fake for user-api.

## Endpoints

- `POST /api/admin/auth/login`, `GET /api/admin/me`
- `GET /api/admin/dashboard`
- `GET /api/admin/users`, `GET /api/admin/users/:id`, `PATCH /api/admin/users/:id/status`, `PATCH /api/admin/users/:id/role`, `POST /api/admin/users/:id/credits`
- `GET|POST /api/admin/suppliers`, `PATCH|DELETE /api/admin/suppliers/:id`
- `GET|POST /api/admin/channels`, `PATCH|DELETE /api/admin/channels/:id`
- `GET|POST /api/admin/models`, `PATCH /api/admin/models/:id`, `POST /api/admin/models/:id/versions`, `PATCH /api/admin/versions/:id`, `PUT /api/admin/versions/:id/price-rules`, `POST /api/admin/versions/:id/bindings`, `PATCH|DELETE /api/admin/bindings/:id`
- `GET /api/admin/tasks`, `GET /api/admin/tasks/:id`, `POST /api/admin/tasks/:id/resolve`
- `GET /api/admin/ledger`, `GET /api/admin/audit-logs`
- `GET /api/admin/settings`, `PATCH /api/admin/settings`

Responses use `{"data": ...}` or `{"error": {"code","message"}}`; lists are paginated as `{items,total,page,page_size}` (default 20, max 100).

## Notes and deviations

- Supplier `api_key` is never returned; only `api_key_masked` + `has_api_key`. Ciphertext is `base64.StdEncoding(nonce[12] || sealed)`, sealed with AES-256-GCM under `SHA-256(CONFIG_ENCRYPTION_KEY)` with a fresh random nonce per encryption.
- Internal user-api calls: non-2xx responses carrying a valid error envelope are forwarded verbatim (status + body); connection failures return `502 UPSTREAM_UNAVAILABLE`; malformed/unexpected upstream responses return `502 UPSTREAM_ERROR`. Successful internal mutations return `{data}` from the downstream response with HTTP 200.
- `kind=adjust` requires a non-empty `note`; body-referenced missing entities return `400 VALIDATION_ERROR`; malformed path UUIDs return `404 NOT_FOUND`.
- Every successful admin mutation writes an `audit_logs` row (metadata never contains secrets, passwords, or keys); failed requests never write audit rows.
- `admin-api` does not run migrations and does not bootstrap admin accounts (done by `user-api`).
- Settings `PATCH` is a bare `{key: value}` object validated against the 8-key whitelist; unknown keys are rejected before any write.

## Limitations

- No rate limiting, refresh tokens, or token revocation (admin JWT lives 12h).
- Audit write failures are logged but do not fail the already-applied mutation.
- Supplier protocols are stored/validated only; provider calls are handled elsewhere (`user-api`).
