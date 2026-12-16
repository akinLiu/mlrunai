-- MLRun AI shared schema (PostgreSQL 16)
-- Shared by user-api (business writes) and admin-api (config writes, read-only business queries).
-- Money is stored in integer micro-USD (1 USD = 1,000,000 micros).

-- ---------------------------------------------------------------------------
-- Unified accounts (users + admins share one account system)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS users (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email             TEXT NOT NULL,
    password_hash     TEXT NOT NULL,
    name              TEXT NOT NULL DEFAULT '',
    role              TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin', 'super_admin')),
    status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    email_verified_at TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_uidx ON users (lower(email));
CREATE INDEX IF NOT EXISTS users_created_at_idx ON users (created_at DESC);

CREATE TABLE IF NOT EXISTS email_tokens (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('verify_email', 'reset_password')),
    code_hash   TEXT NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS email_tokens_user_kind_idx ON email_tokens (user_id, kind, created_at DESC);

-- ---------------------------------------------------------------------------
-- Wallets & ledger (single writer: user-api)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS wallets (
    user_id           UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    available_micros  BIGINT NOT NULL DEFAULT 0 CHECK (available_micros >= 0),
    frozen_micros     BIGINT NOT NULL DEFAULT 0 CHECK (frozen_micros >= 0),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS ledger_entries (
    id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type                     TEXT NOT NULL CHECK (type IN ('grant', 'freeze', 'settle', 'refund', 'adjust')),
    available_delta_micros   BIGINT NOT NULL,
    frozen_delta_micros      BIGINT NOT NULL,
    balance_after_available  BIGINT NOT NULL,
    balance_after_frozen     BIGINT NOT NULL,
    reference_type           TEXT NOT NULL DEFAULT '',
    reference_id             TEXT NOT NULL DEFAULT '',
    idempotency_key          TEXT,
    note                     TEXT NOT NULL DEFAULT '',
    created_by               UUID REFERENCES users(id),
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS ledger_entries_idem_uidx ON ledger_entries (idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS ledger_entries_user_created_idx ON ledger_entries (user_id, created_at DESC, id DESC);

-- ---------------------------------------------------------------------------
-- Platform settings
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- Upstream suppliers, channels, model catalog & pricing (writer: admin-api)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS suppliers (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name              TEXT NOT NULL,
    code              TEXT NOT NULL UNIQUE,
    protocol          TEXT NOT NULL CHECK (protocol IN ('openai_images', 'google_gemini', 'happywan', 'magi2')),
    base_url          TEXT NOT NULL,
    api_key_encrypted TEXT NOT NULL DEFAULT '',
    api_key_masked    TEXT NOT NULL DEFAULT '',
    extra_config      JSONB NOT NULL DEFAULT '{}'::jsonb,
    status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS channels (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    supplier_id     UUID NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    priority        INTEGER NOT NULL DEFAULT 0,
    timeout_seconds INTEGER NOT NULL DEFAULT 120 CHECK (timeout_seconds > 0),
    max_concurrency INTEGER NOT NULL DEFAULT 8 CHECK (max_concurrency > 0),
    enabled         BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (supplier_id, name)
);

CREATE TABLE IF NOT EXISTS models (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug          TEXT NOT NULL UNIQUE,
    name          TEXT NOT NULL,
    vendor        TEXT NOT NULL,
    modality      TEXT NOT NULL CHECK (modality IN ('image', 'video')),
    description   TEXT NOT NULL DEFAULT '',
    display_order INTEGER NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS model_versions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    model_id           UUID NOT NULL REFERENCES models(id) ON DELETE CASCADE,
    version            TEXT NOT NULL,
    label              TEXT NOT NULL,
    capabilities       JSONB NOT NULL DEFAULT '{}'::jsonb,
    param_schema       JSONB NOT NULL DEFAULT '[]'::jsonb,
    base_price_micros  BIGINT NOT NULL DEFAULT 0 CHECK (base_price_micros >= 0),
    status             TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'archived')),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (model_id, version)
);

CREATE TABLE IF NOT EXISTS price_rules (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    model_version_id UUID NOT NULL REFERENCES model_versions(id) ON DELETE CASCADE,
    param_key        TEXT NOT NULL,
    param_value      TEXT NOT NULL,
    price_micros     BIGINT NOT NULL DEFAULT 0 CHECK (price_micros >= 0),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (model_version_id, param_key, param_value)
);

CREATE TABLE IF NOT EXISTS model_bindings (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    model_version_id  UUID NOT NULL REFERENCES model_versions(id) ON DELETE CASCADE,
    channel_id        UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    upstream_model_id TEXT NOT NULL,
    priority          INTEGER NOT NULL DEFAULT 0,
    enabled           BOOLEAN NOT NULL DEFAULT true,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (model_version_id, channel_id, upstream_model_id)
);

-- ---------------------------------------------------------------------------
-- Projects, folders, tags, assets (writer: user-api)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS projects (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_default  BOOLEAN NOT NULL DEFAULT false,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS projects_user_idx ON projects (user_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS projects_default_uidx ON projects (user_id) WHERE is_default;

CREATE TABLE IF NOT EXISTS folders (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS tags (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    color      TEXT NOT NULL DEFAULT '#6366f1',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS assets (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_id   UUID REFERENCES projects(id) ON DELETE SET NULL,
    folder_id    UUID REFERENCES folders(id) ON DELETE SET NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('image', 'video', 'other')),
    filename     TEXT NOT NULL,
    content_type TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL CHECK (size_bytes >= 0),
    storage_key  TEXT NOT NULL,
    source       TEXT NOT NULL DEFAULT 'upload' CHECK (source IN ('upload', 'generated')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS assets_user_created_idx ON assets (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS assets_project_idx ON assets (project_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS assets_folder_idx ON assets (folder_id) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS asset_tags (
    asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    tag_id   UUID NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (asset_id, tag_id)
);

-- ---------------------------------------------------------------------------
-- API keys (writer: user-api)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS api_keys (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    prefix             TEXT NOT NULL,
    key_hash           TEXT NOT NULL UNIQUE,
    status             TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    allowed_model_ids  JSONB,
    spend_limit_micros BIGINT CHECK (spend_limit_micros IS NULL OR spend_limit_micros >= 0),
    last_used_at       TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at         TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS api_keys_user_idx ON api_keys (user_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- Tasks & outputs (writer: user-api)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS tasks (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_id        UUID REFERENCES projects(id) ON DELETE SET NULL,
    source            TEXT NOT NULL DEFAULT 'web' CHECK (source IN ('web', 'api')),
    api_key_id        UUID REFERENCES api_keys(id) ON DELETE SET NULL,
    modality          TEXT NOT NULL CHECK (modality IN ('image', 'video')),
    model_id          UUID NOT NULL,
    model_version_id  UUID NOT NULL,
    model_snapshot    JSONB NOT NULL DEFAULT '{}'::jsonb,
    prompt            TEXT NOT NULL DEFAULT '',
    params            JSONB NOT NULL DEFAULT '{}'::jsonb,
    input_asset_ids   JSONB NOT NULL DEFAULT '[]'::jsonb,
    status            TEXT NOT NULL DEFAULT 'queued'
                      CHECK (status IN ('pending', 'queued', 'running', 'storing', 'succeeded', 'failed', 'canceled', 'verifying')),
    price_micros      BIGINT NOT NULL CHECK (price_micros >= 0),
    settled_micros    BIGINT NOT NULL DEFAULT 0,
    currency          TEXT NOT NULL DEFAULT 'USD',
    pricing_snapshot  JSONB NOT NULL DEFAULT '{}'::jsonb,
    provider_binding_id UUID,
    supplier_id       UUID,
    channel_id        UUID,
    upstream_model_id TEXT,
    upstream_task_id  TEXT,
    idempotency_key   TEXT,
    request_hash      TEXT,
    attempts          INTEGER NOT NULL DEFAULT 0,
    next_poll_at      TIMESTAMPTZ,
    error_code        TEXT,
    error_message     TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at        TIMESTAMPTZ,
    finished_at       TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_idem_uidx ON tasks (user_id, source, idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS tasks_user_created_idx ON tasks (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS tasks_project_idx ON tasks (project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS tasks_worker_idx ON tasks (status, next_poll_at) WHERE status IN ('queued', 'running');

CREATE TABLE IF NOT EXISTS task_outputs (
    task_id    UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    asset_id   UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (task_id, asset_id)
);

CREATE TABLE IF NOT EXISTS task_events (
    id         BIGSERIAL PRIMARY KEY,
    task_id    UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    status     TEXT NOT NULL,
    message    TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS task_events_task_idx ON task_events (task_id, id);

-- ---------------------------------------------------------------------------
-- Admin audit log (writer: admin-api)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS audit_logs (
    id            BIGSERIAL PRIMARY KEY,
    actor_user_id UUID,
    actor_email   TEXT NOT NULL DEFAULT '',
    action        TEXT NOT NULL,
    target_type   TEXT NOT NULL DEFAULT '',
    target_id     TEXT NOT NULL DEFAULT '',
    metadata      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS audit_logs_created_idx ON audit_logs (created_at DESC, id DESC);
