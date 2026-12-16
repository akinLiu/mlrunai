SHELL := /bin/bash
NODE_BIN := /Users/akin/.nvm/versions/node/v22.22.3/bin
TEST_DB_URL ?= postgres://mlrunai:mlrunai@localhost:5432/mlrunai_test?sslmode=disable

.PHONY: infra test-db test-user-api test-admin-api test-all build-web run-user-api run-admin-api

infra:
	docker compose up -d postgres

test-db: infra
	docker compose exec -T postgres psql -U mlrunai -d mlrunai -tAc "SELECT 1 FROM pg_database WHERE datname='mlrunai_test'" | grep -q 1 || docker compose exec -T postgres createdb -U mlrunai mlrunai_test
	@echo "mlrunai_test ready"

test-user-api:
	cd user-api && TEST_DATABASE_URL="$(TEST_DB_URL)" go test ./...

test-admin-api:
	cd admin-api && TEST_DATABASE_URL="$(TEST_DB_URL)" go test ./...

test-all: test-db test-user-api test-admin-api

build-web:
	cd user-web && PATH="$(NODE_BIN):$$PATH" npm run build
	cd admin-web && PATH="$(NODE_BIN):$$PATH" npm run build
