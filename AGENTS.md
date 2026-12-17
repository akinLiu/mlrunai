# Repository Guidelines

## Project Structure & Module Organization

MLRun AI has four independently runnable projects. Both Go APIs start in `cmd/server/` and keep application packages in `internal/`. Both Vue 3 apps organize `src/` into views, components, Pinia stores, API clients, and styles. Static user-facing assets live in `user-web/public/`.

- `user-api/` and `user-web/` serve the studio and user accounts. The API also runs generation workers and owns wallet and ledger writes.
- `admin-api/` and `admin-web/` manage suppliers, models, pricing, and settings. Route administrative credit changes through the user API’s internal endpoints.
- `migrations/` contains numbered PostgreSQL schema and seed files. Consult `docs/` for architecture and API contracts.

## Build, Test, and Development Commands

Use Docker, Go 1.24+, and Node.js 22. For a fresh checkout, copy `.env.example` to `.env`, `user-api/.env`, and `admin-api/.env`. Keep secrets out of Git.

- Run `make infra` from the root to start PostgreSQL. Wait for it to accept connections.
- Run `go run ./cmd/server` in each API directory in separate terminals. User and admin services listen on ports 8080 and 8081 respectively.
- Run `npm ci` in each web directory, then `npm run dev` to start Vite on 5173 (user) or 5174 (admin).
- Run `npm run build` in each web project to type-check and build production assets.

## Coding Style & Naming Conventions

Format Go with `gofmt` and use lowercase package names. Use two-space indentation in Vue and TypeScript, PascalCase component filenames, and camelCase functions and variables. Follow the existing `<script setup lang="ts">` pattern.

## Testing Guidelines

Use Go’s `testing` package with `TestName` functions in `*_test.go`. Run `make test-all` from the root to prepare `mlrunai_test` and run both API suites sequentially. Integration tests reset the schema. Never point `TEST_DB_URL` at a development or production database.

Run `npm test` in each web app for Vitest. Place user tests in `user-web/tests/*.spec.ts` and admin tests beside source files as `*.test.ts`. For cross-service changes, run `node scripts/e2e.mjs` from the root.

## Commit & Pull Request Guidelines

The only commit is `chore: initial commit`. Follow its short, type-prefixed style, such as `fix: prevent duplicate refunds`. Describe affected services, link relevant issues, and list checks run. Include screenshots for UI changes and flag migration or configuration changes.
