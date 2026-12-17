package httpapi

import (
	"bytes"
	"encoding/json"
	"time"
)

// scanner is implemented by pgx.Row and pgx.Rows.
type scanner interface {
	Scan(dest ...any) error
}

func utc(t time.Time) time.Time { return t.UTC() }

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func rawOr(b []byte, def string) json.RawMessage {
	t := bytes.TrimSpace(b)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return json.RawMessage(def)
	}
	return json.RawMessage(t)
}

func rawOrNull(b []byte) json.RawMessage {
	t := bytes.TrimSpace(b)
	if len(t) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(t)
}

// ---- Users / wallet / api keys --------------------------------------------

// UserDTO is the public user object shared with user-api.
type UserDTO struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	Name            string     `json:"name"`
	Role            string     `json:"role"`
	Status          string     `json:"status"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

func scanUser(row scanner) (*UserDTO, error) {
	var u UserDTO
	var verified *time.Time
	var created time.Time
	if err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.Status, &verified, &created); err != nil {
		return nil, err
	}
	u.EmailVerifiedAt = utcPtr(verified)
	u.CreatedAt = utc(created)
	return &u, nil
}

// WalletDTO is the wallet view embedded in admin responses.
type WalletDTO struct {
	AvailableMicros int64  `json:"available_micros"`
	FrozenMicros    int64  `json:"frozen_micros"`
	Currency        string `json:"currency"`
}

// UserListItemDTO is one row of GET /api/admin/users.
type UserListItemDTO struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	Name            string     `json:"name"`
	Role            string     `json:"role"`
	Status          string     `json:"status"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	CreatedAt       time.Time  `json:"created_at"`
	AvailableMicros int64      `json:"available_micros"`
	FrozenMicros    int64      `json:"frozen_micros"`
	TasksCount      int64      `json:"tasks_count"`
}

// APIKeyDTO is the admin view of an API key (never includes the key hash).
type APIKeyDTO struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Prefix           string          `json:"prefix"`
	Status           string          `json:"status"`
	AllowedModelIDs  json.RawMessage `json:"allowed_model_ids"`
	SpendLimitMicros *int64          `json:"spend_limit_micros"`
	LastUsedAt       *time.Time      `json:"last_used_at"`
	CreatedAt        time.Time       `json:"created_at"`
	RevokedAt        *time.Time      `json:"revoked_at"`
}

// ---- Tasks -----------------------------------------------------------------

// TaskEventDTO is one task status transition.
type TaskEventDTO struct {
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

// TaskDTO is the admin view of a task, including the owner's email.
type TaskDTO struct {
	ID                string          `json:"id"`
	UserID            string          `json:"user_id"`
	UserEmail         string          `json:"user_email"`
	ProjectID         *string         `json:"project_id"`
	Source            string          `json:"source"`
	APIKeyID          *string         `json:"api_key_id"`
	Modality          string          `json:"modality"`
	ModelID           string          `json:"model_id"`
	ModelVersionID    string          `json:"model_version_id"`
	ModelSlug         string          `json:"model_slug"`
	ModelVersion      string          `json:"model_version"`
	ModelName         string          `json:"model_name"`
	ModelVersionLabel string          `json:"model_version_label"`
	Prompt            string          `json:"prompt"`
	Params            json.RawMessage `json:"params"`
	InputAssetIDs     json.RawMessage `json:"input_asset_ids"`
	Status            string          `json:"status"`
	PriceMicros       int64           `json:"price_micros"`
	SettledMicros     int64           `json:"settled_micros"`
	Currency          string          `json:"currency"`
	PricingSnapshot   json.RawMessage `json:"pricing_snapshot"`
	ProviderBindingID *string         `json:"provider_binding_id"`
	SupplierID        *string         `json:"supplier_id"`
	ChannelID         *string         `json:"channel_id"`
	UpstreamModelID   *string         `json:"upstream_model_id"`
	UpstreamTaskID    *string         `json:"upstream_task_id"`
	Attempts          int             `json:"attempts"`
	ErrorCode         *string         `json:"error_code"`
	ErrorMessage      *string         `json:"error_message"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
	StartedAt         *time.Time      `json:"started_at"`
	FinishedAt        *time.Time      `json:"finished_at"`
}

// TaskDetailDTO is GET /api/admin/tasks/:id.
type TaskDetailDTO struct {
	TaskDTO
	Events       []TaskEventDTO `json:"events"`
	SupplierName *string        `json:"supplier_name"`
	ChannelName  *string        `json:"channel_name"`
}

// StatusCountDTO is one entry of dashboard tasks_by_status.
type StatusCountDTO struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

// DashboardDTO is GET /api/admin/dashboard.
type DashboardDTO struct {
	UsersTotal     int64            `json:"users_total"`
	ActiveUsers    int64            `json:"active_users"`
	TasksTotal     int64            `json:"tasks_total"`
	TasksInFlight  int64            `json:"tasks_in_flight"`
	TasksSucceeded int64            `json:"tasks_succeeded"`
	TasksFailed    int64            `json:"tasks_failed"`
	SettledMicros  int64            `json:"settled_micros"`
	TasksByStatus  []StatusCountDTO `json:"tasks_by_status"`
	RecentTasks    []TaskDTO        `json:"recent_tasks"`
}

// ---- Ledger / audit --------------------------------------------------------

// LedgerEntryDTO is one immutable ledger row plus the owner's email.
type LedgerEntryDTO struct {
	ID                    string    `json:"id"`
	UserID                string    `json:"user_id"`
	UserEmail             string    `json:"user_email"`
	Type                  string    `json:"type"`
	AvailableDeltaMicros  int64     `json:"available_delta_micros"`
	FrozenDeltaMicros     int64     `json:"frozen_delta_micros"`
	BalanceAfterAvailable int64     `json:"balance_after_available"`
	BalanceAfterFrozen    int64     `json:"balance_after_frozen"`
	ReferenceType         string    `json:"reference_type"`
	ReferenceID           string    `json:"reference_id"`
	IdempotencyKey        *string   `json:"idempotency_key"`
	Note                  string    `json:"note"`
	CreatedBy             *string   `json:"created_by"`
	CreatedAt             time.Time `json:"created_at"`
}

// AuditLogDTO is one admin audit log row.
type AuditLogDTO struct {
	ID          int64           `json:"id"`
	ActorUserID *string         `json:"actor_user_id"`
	ActorEmail  string          `json:"actor_email"`
	Action      string          `json:"action"`
	TargetType  string          `json:"target_type"`
	TargetID    string          `json:"target_id"`
	Metadata    json.RawMessage `json:"metadata"`
	CreatedAt   time.Time       `json:"created_at"`
}

// ---- Suppliers / channels --------------------------------------------------

// SupplierDTO is the admin view of a supplier. Secrets are never exposed:
// only api_key_masked and has_api_key are returned.
type SupplierDTO struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Code          string          `json:"code"`
	Protocol      string          `json:"protocol"`
	BaseURL       string          `json:"base_url"`
	APIKeyMasked  string          `json:"api_key_masked"`
	HasAPIKey     bool            `json:"has_api_key"`
	ExtraConfig   json.RawMessage `json:"extra_config"`
	Status        string          `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	ChannelsCount int64           `json:"channels_count"`
}

// supplierRecord is SupplierDTO plus the encrypted key, used internally only.
type supplierRecord struct {
	SupplierDTO
	APIKeyEncrypted string
}

// ChannelDTO is the admin view of a channel.
type ChannelDTO struct {
	ID               string    `json:"id"`
	SupplierID       string    `json:"supplier_id"`
	SupplierName     string    `json:"supplier_name"`
	SupplierProtocol string    `json:"supplier_protocol"`
	Name             string    `json:"name"`
	Priority         int       `json:"priority"`
	TimeoutSeconds   int       `json:"timeout_seconds"`
	MaxConcurrency   int       `json:"max_concurrency"`
	Enabled          bool      `json:"enabled"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	BindingsCount    int64     `json:"bindings_count"`
}

// ---- Model catalog ---------------------------------------------------------

// PriceRuleDTO is one parameter price rule.
type PriceRuleDTO struct {
	ParamKey    string `json:"param_key"`
	ParamValue  string `json:"param_value"`
	PriceMicros int64  `json:"price_micros"`
}

// BindingDTO is one version -> channel/upstream-model mapping with resolved
// channel and supplier status.
type BindingDTO struct {
	Weight           int       `json:"weight"`
	ChannelPriority  int       `json:"channel_priority"`
	ID               string    `json:"id"`
	ModelVersionID   string    `json:"model_version_id"`
	ChannelID        string    `json:"channel_id"`
	ChannelName      string    `json:"channel_name"`
	SupplierID       string    `json:"supplier_id"`
	SupplierName     string    `json:"supplier_name"`
	SupplierProtocol string    `json:"supplier_protocol"`
	UpstreamModelID  string    `json:"upstream_model_id"`
	Priority         int       `json:"priority"`
	Enabled          bool      `json:"enabled"`
	ChannelEnabled   bool      `json:"channel_enabled"`
	SupplierStatus   string    `json:"supplier_status"`
	CreatedAt        time.Time `json:"created_at"`
}

// VersionDTO is a model version with its price rules and bindings.
type VersionDTO struct {
	ID              string          `json:"id"`
	ModelID         string          `json:"model_id"`
	Version         string          `json:"version"`
	Label           string          `json:"label"`
	Capabilities    json.RawMessage `json:"capabilities"`
	ParamSchema     json.RawMessage `json:"param_schema"`
	BasePriceMicros int64           `json:"base_price_micros"`
	Status          string          `json:"status"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	PriceRules      []PriceRuleDTO  `json:"price_rules"`
	Bindings        []BindingDTO    `json:"bindings"`
}

// ModelDTO is a model with nested versions.
type ModelDTO struct {
	ID           string       `json:"id"`
	Slug         string       `json:"slug"`
	Name         string       `json:"name"`
	Vendor       string       `json:"vendor"`
	Modality     string       `json:"modality"`
	Description  string       `json:"description"`
	DisplayOrder int          `json:"display_order"`
	Status       string       `json:"status"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Versions     []VersionDTO `json:"versions"`
}

// SettingDTO is one platform setting row.
type SettingDTO struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// ---- Scan helpers ----------------------------------------------------------

const supplierSelectColumns = `s.id, s.name, s.code, s.protocol, s.base_url, s.api_key_encrypted, s.api_key_masked, s.extra_config, s.status, s.created_at, s.updated_at, (SELECT COUNT(*) FROM channels c WHERE c.supplier_id = s.id)`

func scanSupplier(row scanner) (*supplierRecord, error) {
	var r supplierRecord
	var extra []byte
	var created, updated time.Time
	if err := row.Scan(
		&r.ID, &r.Name, &r.Code, &r.Protocol, &r.BaseURL, &r.APIKeyEncrypted, &r.APIKeyMasked,
		&extra, &r.Status, &created, &updated, &r.ChannelsCount,
	); err != nil {
		return nil, err
	}
	r.ExtraConfig = rawOr(extra, "{}")
	r.HasAPIKey = r.APIKeyEncrypted != ""
	r.CreatedAt = utc(created)
	r.UpdatedAt = utc(updated)
	return &r, nil
}

const channelSelectColumns = `c.id, c.supplier_id, s.name, s.protocol, c.name, c.priority, c.timeout_seconds, c.max_concurrency, c.enabled, c.created_at, c.updated_at, (SELECT COUNT(*) FROM model_bindings b WHERE b.channel_id = c.id)`

const channelFrom = ` FROM channels c JOIN suppliers s ON s.id = c.supplier_id `

func scanChannel(row scanner) (*ChannelDTO, error) {
	var ch ChannelDTO
	var created, updated time.Time
	if err := row.Scan(
		&ch.ID, &ch.SupplierID, &ch.SupplierName, &ch.SupplierProtocol, &ch.Name, &ch.Priority,
		&ch.TimeoutSeconds, &ch.MaxConcurrency, &ch.Enabled, &created, &updated, &ch.BindingsCount,
	); err != nil {
		return nil, err
	}
	ch.CreatedAt = utc(created)
	ch.UpdatedAt = utc(updated)
	return &ch, nil
}

const bindingSelectColumns = `b.id, b.model_version_id, b.channel_id, c.name, c.supplier_id, s.name, s.protocol, b.upstream_model_id, b.priority, b.weight, c.priority, b.enabled, c.enabled, s.status, b.created_at`

const bindingFrom = ` FROM model_bindings b JOIN channels c ON c.id = b.channel_id JOIN suppliers s ON s.id = c.supplier_id `

func scanBinding(row scanner) (*BindingDTO, error) {
	var b BindingDTO
	var created time.Time
	if err := row.Scan(
		&b.ID, &b.ModelVersionID, &b.ChannelID, &b.ChannelName, &b.SupplierID, &b.SupplierName,
		&b.SupplierProtocol, &b.UpstreamModelID, &b.Priority, &b.Weight, &b.ChannelPriority, &b.Enabled, &b.ChannelEnabled,
		&b.SupplierStatus, &created,
	); err != nil {
		return nil, err
	}
	b.CreatedAt = utc(created)
	return &b, nil
}

const versionSelectColumns = `mv.id, mv.model_id, mv.version, mv.label, mv.capabilities, mv.param_schema, mv.base_price_micros, mv.status, mv.created_at, mv.updated_at`

func scanVersion(row scanner) (*VersionDTO, error) {
	var v VersionDTO
	var caps, schema []byte
	var created, updated time.Time
	if err := row.Scan(
		&v.ID, &v.ModelID, &v.Version, &v.Label, &caps, &schema, &v.BasePriceMicros,
		&v.Status, &created, &updated,
	); err != nil {
		return nil, err
	}
	v.Capabilities = rawOr(caps, "{}")
	v.ParamSchema = rawOr(schema, "[]")
	v.CreatedAt = utc(created)
	v.UpdatedAt = utc(updated)
	v.PriceRules = make([]PriceRuleDTO, 0)
	v.Bindings = make([]BindingDTO, 0)
	return &v, nil
}

const taskSelectColumns = `t.id, t.user_id, u.email, t.project_id, t.source, t.api_key_id, t.modality,
	t.model_id, t.model_version_id, COALESCE(m.slug, ''), COALESCE(mv.version, ''), COALESCE(m.name, ''), COALESCE(mv.label, ''),
	t.prompt, t.params, t.input_asset_ids, t.status, t.price_micros, t.settled_micros, t.currency,
	t.pricing_snapshot, t.provider_binding_id, t.supplier_id, t.channel_id, t.upstream_model_id, t.upstream_task_id,
	t.attempts, t.error_code, t.error_message, t.created_at, t.updated_at, t.started_at, t.finished_at`

const taskFrom = ` FROM tasks t JOIN users u ON u.id = t.user_id LEFT JOIN models m ON m.id = t.model_id LEFT JOIN model_versions mv ON mv.id = t.model_version_id `

// scanTask scans taskSelectColumns and stores any extra trailing destinations
// into extra. Additional selected columns must come after taskSelectColumns.
func scanTask(row scanner, extra ...any) (*TaskDTO, error) {
	var t TaskDTO
	var params, inputAssets, pricing []byte
	var created, updated time.Time
	dest := []any{
		&t.ID, &t.UserID, &t.UserEmail, &t.ProjectID, &t.Source, &t.APIKeyID, &t.Modality,
		&t.ModelID, &t.ModelVersionID, &t.ModelSlug, &t.ModelVersion, &t.ModelName, &t.ModelVersionLabel,
		&t.Prompt, &params, &inputAssets, &t.Status, &t.PriceMicros, &t.SettledMicros, &t.Currency,
		&pricing, &t.ProviderBindingID, &t.SupplierID, &t.ChannelID, &t.UpstreamModelID, &t.UpstreamTaskID,
		&t.Attempts, &t.ErrorCode, &t.ErrorMessage, &created, &updated, &t.StartedAt, &t.FinishedAt,
	}
	dest = append(dest, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	t.Params = rawOr(params, "{}")
	t.InputAssetIDs = rawOr(inputAssets, "[]")
	t.PricingSnapshot = rawOr(pricing, "{}")
	t.CreatedAt = utc(created)
	t.UpdatedAt = utc(updated)
	t.StartedAt = utcPtr(t.StartedAt)
	t.FinishedAt = utcPtr(t.FinishedAt)
	return &t, nil
}
