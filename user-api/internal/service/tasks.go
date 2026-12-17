package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/pricing"
)

// Task statuses.
const (
	TaskStatusPending   = "pending"
	TaskStatusQueued    = "queued"
	TaskStatusRunning   = "running"
	TaskStatusStoring   = "storing"
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"
	TaskStatusCanceled  = "canceled"
	TaskStatusVerifying = "verifying"
)

// TaskSources.
const (
	SourceWeb = "web"
	SourceAPI = "api"
)

// InFlightStatuses are task statuses that count against concurrency limits,
// spend limits and as "in flight" tasks.
var InFlightStatuses = []string{TaskStatusPending, TaskStatusQueued, TaskStatusRunning, TaskStatusStoring, TaskStatusVerifying}

// IsValidTaskStatus reports whether s is a known task status.
func IsValidTaskStatus(s string) bool {
	switch s {
	case TaskStatusPending, TaskStatusQueued, TaskStatusRunning, TaskStatusStoring,
		TaskStatusSucceeded, TaskStatusFailed, TaskStatusCanceled, TaskStatusVerifying:
		return true
	}
	return false
}

// TaskOutput is a generated output attached to a task.
type TaskOutput struct {
	AssetID     string `json:"asset_id"`
	Kind        string `json:"kind"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

// Task is the public JSON representation of a generation task.
type Task struct {
	ID                string         `json:"id"`
	Status            string         `json:"status"`
	Modality          string         `json:"modality"`
	Source            string         `json:"source"`
	ProjectID         *string        `json:"project_id"`
	ModelID           string         `json:"model_id"`
	ModelVersionID    string         `json:"model_version_id"`
	ModelSlug         string         `json:"model_slug"`
	ModelVersion      string         `json:"model_version"`
	ModelName         string         `json:"model_name"`
	ModelVersionLabel string         `json:"model_version_label"`
	Prompt            string         `json:"prompt"`
	Params            map[string]any `json:"params"`
	InputAssetIDs     []string       `json:"input_asset_ids"`
	PriceMicros       int64          `json:"price_micros"`
	SettledMicros     int64          `json:"settled_micros"`
	Currency          string         `json:"currency"`
	ErrorCode         *string        `json:"error_code"`
	ErrorMessage      *string        `json:"error_message"`
	Outputs           []TaskOutput   `json:"outputs"`
	CreatedAt         time.Time      `json:"created_at"`
	StartedAt         *time.Time     `json:"started_at"`
	FinishedAt        *time.Time     `json:"finished_at"`
}

// ModelSnapshot is persisted in tasks.model_snapshot at creation time.
type ModelSnapshot struct {
	ModelID           string `json:"model_id"`
	ModelVersionID    string `json:"model_version_id"`
	ModelSlug         string `json:"model_slug"`
	ModelName         string `json:"model_name"`
	ModelVendor       string `json:"model_vendor"`
	ModelVersion      string `json:"model_version"`
	ModelVersionLabel string `json:"model_version_label"`
	Modality          string `json:"modality"`
}

// PricingSnapshot is persisted in tasks.pricing_snapshot at creation time.
type PricingSnapshot struct {
	BasePriceMicros int64               `json:"base_price_micros"`
	MatchedRules    []pricing.PriceRule `json:"matched_rules"`
	TotalMicros     int64               `json:"total_micros"`
	Currency        string              `json:"currency"`
}

// CreateTaskInput describes a task creation request from web or open API.
type CreateTaskInput struct {
	UserID         string
	Source         string // web | api
	APIKey         *APIKey
	ProjectID      *string
	ModelVersionID string
	Prompt         string
	Params         map[string]any
	InputAssetIDs  []string
	IdempotencyKey *string
}

// taskHashPayload is the canonical request representation hashed for
// idempotency comparisons.
type taskHashPayload struct {
	ProjectID      string         `json:"project_id"`
	ModelVersionID string         `json:"model_version_id"`
	Prompt         string         `json:"prompt"`
	ResolvedParams map[string]any `json:"resolved_params"`
	InputAssetIDs  []string       `json:"input_asset_ids"`
}

func computeRequestHash(projectID, modelVersionID, prompt string, resolved map[string]any, inputAssetIDs []string) string {
	if resolved == nil {
		resolved = map[string]any{}
	}
	if inputAssetIDs == nil {
		inputAssetIDs = []string{}
	}
	payload := taskHashPayload{
		ProjectID:      projectID,
		ModelVersionID: modelVersionID,
		Prompt:         prompt,
		ResolvedParams: resolved,
		InputAssetIDs:  inputAssetIDs,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type modelVersionInfo struct {
	VersionID    string
	ModelID      string
	Version      string
	Label        string
	Capabilities []byte
	ParamSchema  []byte
	BasePrice    int64
	VersionState string
	ModelState   string
	Slug         string
	ModelName    string
	Vendor       string
	Modality     string
}

type bindingChoice struct {
	Weight          int64
	BindingID       string
	ChannelID       string
	SupplierID      string
	UpstreamModelID string
}

func (s *Service) loadModelVersion(ctx context.Context, q database.DBTX, versionID string) (modelVersionInfo, error) {
	var m modelVersionInfo
	err := q.QueryRow(ctx, `
		SELECT mv.id::text, mv.model_id::text, mv.version, mv.label,
		       COALESCE(mv.capabilities, '{}'::jsonb), COALESCE(mv.param_schema, '[]'::jsonb),
		       mv.base_price_micros, mv.status,
		       m.slug, m.name, m.vendor, m.modality, m.status
		FROM model_versions mv
		JOIN models m ON m.id = mv.model_id
		WHERE mv.id = $1`, versionID).Scan(
		&m.VersionID, &m.ModelID, &m.Version, &m.Label, &m.Capabilities, &m.ParamSchema,
		&m.BasePrice, &m.VersionState, &m.Slug, &m.ModelName, &m.Vendor, &m.Modality, &m.ModelState)
	if errors.Is(err, pgx.ErrNoRows) {
		return modelVersionInfo{}, notFound("model version")
	}
	return m, err
}

// requiresPrompt decides whether a model requires a non-empty text prompt based
// on its capabilities (text_to_image / text_to_video). Models with no
// recognized capability flags are treated as text-driven.
func requiresPrompt(capabilitiesRaw []byte) bool {
	var caps map[string]any
	if err := json.Unmarshal(capabilitiesRaw, &caps); err != nil || len(caps) == 0 {
		return true
	}
	hasKey := false
	requires := false
	for _, k := range []string{"text_to_image", "text_to_video"} {
		if v, ok := caps[k]; ok {
			hasKey = true
			if b, ok := v.(bool); ok && b {
				requires = true
			}
		}
	}
	if !hasKey {
		return true
	}
	return requires
}

func (s *Service) selectBinding(ctx context.Context, q database.DBTX, versionID string) (bindingChoice, error) {
	// A binding can override the shared channel tier for this version.
	rows, err := q.Query(ctx, `
		SELECT b.id::text, b.channel_id::text, c.supplier_id::text, b.upstream_model_id, b.weight
		FROM model_bindings b
		JOIN channels c ON c.id = b.channel_id
		JOIN suppliers s ON s.id = c.supplier_id
		WHERE b.model_version_id = $1 AND b.enabled AND c.enabled AND s.status = 'active'
		ORDER BY b.priority DESC, c.priority DESC
		FETCH FIRST 1 ROW WITH TIES`, versionID)
	if err != nil {
		return bindingChoice{}, err
	}
	defer rows.Close()
	var choices []bindingChoice
	for rows.Next() {
		var b bindingChoice
		if err := rows.Scan(&b.BindingID, &b.ChannelID, &b.SupplierID, &b.UpstreamModelID, &b.Weight); err != nil {
			return bindingChoice{}, err
		}
		choices = append(choices, b)
	}
	if err := rows.Err(); err != nil {
		return bindingChoice{}, err
	}
	if len(choices) == 0 {
		return bindingChoice{}, apperr.ModelUnavailable("No available channel for this model")
	}
	return weightedBinding(choices, rand.Int64N), nil
}

// Each positive weight owns that many consecutive tickets. The chosen route
// is persisted on the task so polling and idempotent replays never redraw.
func weightedBinding(choices []bindingChoice, draw func(int64) int64) bindingChoice {
	var total int64
	for _, b := range choices {
		total += b.Weight
	}
	ticket := draw(total)
	for _, b := range choices {
		if ticket < b.Weight {
			return b
		}
		ticket -= b.Weight
	}
	panic("invalid binding weight or ticket")
}

// validateInputAssets verifies that every asset id exists, belongs to the user
// and is not deleted. Any missing/foreign asset yields 404 NOT_FOUND.
func (s *Service) validateInputAssets(ctx context.Context, q database.DBTX, userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.ToLower(strings.TrimSpace(raw))
		if _, err := uuid.Parse(id); err != nil {
			return notFound("asset")
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	var count int
	if err := q.QueryRow(ctx,
		`SELECT count(*) FROM assets WHERE id = ANY($1::uuid[]) AND user_id = $2 AND deleted_at IS NULL`,
		unique, userID).Scan(&count); err != nil {
		return err
	}
	if count != len(unique) {
		return notFound("asset")
	}
	return nil
}

func (s *Service) loadPriceRules(ctx context.Context, q database.DBTX, versionID string) ([]pricing.PriceRule, error) {
	rows, err := q.Query(ctx, `
		SELECT param_key, param_value, price_micros
		FROM price_rules WHERE model_version_id = $1
		ORDER BY param_key ASC, param_value ASC`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := make([]pricing.PriceRule, 0)
	for rows.Next() {
		var r pricing.PriceRule
		if err := rows.Scan(&r.ParamKey, &r.ParamValue, &r.PriceMicros); err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

// CreateTask validates a task submission, enforces idempotency, concurrency,
// spend limits and balance availability, freezes the price and inserts the task
// as queued — all in one transaction. It returns the task and whether it was
// newly created (false means an idempotent replay of an existing task).
func (s *Service) CreateTask(ctx context.Context, in CreateTaskInput) (Task, bool, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Task{}, false, err
	}
	if in.Source != SourceWeb && in.Source != SourceAPI {
		return Task{}, false, apperr.Internal("invalid task source")
	}
	if in.Source == SourceAPI && in.APIKey == nil {
		return Task{}, false, apperr.Internal("api task requires an API key")
	}

	// 1. Resolve project (default project when omitted) and verify ownership.
	var projectID string
	if in.ProjectID != nil && strings.TrimSpace(*in.ProjectID) != "" {
		pid := strings.ToLower(strings.TrimSpace(*in.ProjectID))
		if _, err := uuid.Parse(pid); err != nil {
			return Task{}, false, notFound("project")
		}
		var ok bool
		if err := s.Pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1 AND user_id = $2)`, pid, in.UserID).Scan(&ok); err != nil {
			return Task{}, false, err
		}
		if !ok {
			return Task{}, false, notFound("project")
		}
		projectID = pid
	} else {
		def, err := s.EnsureDefaultProject(ctx, s.Pool, in.UserID)
		if err != nil {
			return Task{}, false, err
		}
		projectID = def
	}

	// 2. Load model version + model.
	versionID := strings.ToLower(strings.TrimSpace(in.ModelVersionID))
	if _, err := uuid.Parse(versionID); err != nil {
		return Task{}, false, notFound("model version")
	}
	mv, err := s.loadModelVersion(ctx, s.Pool, versionID)
	if err != nil {
		return Task{}, false, err
	}
	if in.APIKey != nil && !in.APIKey.AllowsModel(mv.VersionID) {
		return Task{}, false, apperr.ModelNotAllowed()
	}

	// 3. Validate params against param_schema (fills defaults, rejects unknown).
	resolved, err := pricing.ValidateParams(mv.ParamSchema, in.Params)
	if err != nil {
		return Task{}, false, apperr.Validation(err.Error())
	}
	// Ensure resolved is non-nil so JSON columns are objects.
	if resolved == nil {
		resolved = map[string]any{}
	}

	// 4. Prompt requirement for text-to-image / text-to-video models.
	if requiresPrompt(mv.Capabilities) && strings.TrimSpace(in.Prompt) == "" {
		return Task{}, false, apperr.Validation("prompt is required for this model")
	}

	// 5. Normalize idempotency key and compute the canonical request hash.
	var idemKey *string
	if in.IdempotencyKey != nil {
		if k := strings.TrimSpace(*in.IdempotencyKey); k != "" {
			if len(k) > 255 {
				return Task{}, false, apperr.Validation("idempotency_key must be at most 255 characters")
			}
			idemKey = &k
		}
	}
	inputAssetIDs := in.InputAssetIDs
	if inputAssetIDs == nil {
		inputAssetIDs = []string{}
	}
	requestHash := computeRequestHash(projectID, mv.VersionID, in.Prompt, resolved, inputAssetIDs)

	// 6. Fast-path idempotency lookup.
	if idemKey != nil {
		if task, found, err := s.lookupIdempotentTask(ctx, s.Pool, in.UserID, in.Source, *idemKey, requestHash); err != nil {
			return Task{}, false, err
		} else if found {
			return task, false, nil
		}
	}

	// 7. Model/version must be active and a provider binding must be available.
	if mv.VersionState != "active" || mv.ModelState != "active" {
		return Task{}, false, apperr.ModelUnavailable("This model version is not available")
	}
	binding, err := s.selectBinding(ctx, s.Pool, mv.VersionID)
	if err != nil {
		return Task{}, false, err
	}

	// 8. Input assets must exist, be owned and not deleted.
	if err := s.validateInputAssets(ctx, s.Pool, in.UserID, inputAssetIDs); err != nil {
		return Task{}, false, err
	}

	// 9. Price = base + matching rules.
	rules, err := s.loadPriceRules(ctx, s.Pool, mv.VersionID)
	if err != nil {
		return Task{}, false, err
	}
	totalPrice, matchedRules := pricing.ComputePrice(mv.BasePrice, rules, resolved)

	// 10. Snapshots.
	modelSnap := ModelSnapshot{
		ModelID:           mv.ModelID,
		ModelVersionID:    mv.VersionID,
		ModelSlug:         mv.Slug,
		ModelName:         mv.ModelName,
		ModelVendor:       mv.Vendor,
		ModelVersion:      mv.Version,
		ModelVersionLabel: mv.Label,
		Modality:          mv.Modality,
	}
	pricingSnap := PricingSnapshot{
		BasePriceMicros: mv.BasePrice,
		MatchedRules:    matchedRules,
		TotalMicros:     totalPrice,
		Currency:        "USD",
	}
	modelSnapJSON, err := json.Marshal(modelSnap)
	if err != nil {
		return Task{}, false, err
	}
	pricingSnapJSON, err := json.Marshal(pricingSnap)
	if err != nil {
		return Task{}, false, err
	}
	paramsJSON, err := json.Marshal(resolved)
	if err != nil {
		return Task{}, false, err
	}
	inputIDsJSON, err := json.Marshal(inputAssetIDs)
	if err != nil {
		return Task{}, false, err
	}

	var (
		createdTaskID string
		replayTaskID  string
		replayed      bool
	)
	err = database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		// Lock the wallet row: serializes all task creations (and other wallet
		// mutations) for this user, making concurrency/spend/balance checks and
		// the subsequent freeze atomic.
		wallet, err := lockWalletRow(ctx, tx, in.UserID)
		if err != nil {
			return err
		}

		// Re-check idempotency under the lock (a concurrent identical request
		// may have committed while we waited).
		if idemKey != nil {
			var (
				existingID   string
				existingHash *string
			)
			err := tx.QueryRow(ctx, `
				SELECT id::text, request_hash FROM tasks
				WHERE user_id = $1 AND source = $2 AND idempotency_key = $3`,
				in.UserID, in.Source, *idemKey).Scan(&existingID, &existingHash)
			if err == nil {
				if existingHash == nil || *existingHash != requestHash {
					return apperr.IdempotencyConflict()
				}
				replayTaskID = existingID
				replayed = true
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}

		// Concurrency limit per user.
		var userInFlight int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM tasks
			WHERE user_id = $1 AND status = ANY($2::text[])`,
			in.UserID, InFlightStatuses).Scan(&userInFlight); err != nil {
			return err
		}
		if userInFlight >= settings.MaxConcurrentTasksPerUser {
			return apperr.ConcurrencyLimit()
		}

		if in.APIKey != nil {
			// Concurrency limit per API key.
			var keyInFlight int
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM tasks
				WHERE api_key_id = $1 AND status = ANY($2::text[])`,
				in.APIKey.ID, InFlightStatuses).Scan(&keyInFlight); err != nil {
				return err
			}
			if keyInFlight >= settings.MaxConcurrentTasksPerAPIKey {
				return apperr.ConcurrencyLimit()
			}
			// Spend limit: settled + in-flight + new price <= limit.
			if in.APIKey.SpendLimitMicros != nil {
				var settled, inFlight int64
				if err := tx.QueryRow(ctx, `
					SELECT
						COALESCE(SUM(CASE WHEN status = 'succeeded' THEN settled_micros ELSE 0 END), 0),
						COALESCE(SUM(CASE WHEN status = ANY($2::text[]) THEN price_micros ELSE 0 END), 0)
					FROM tasks WHERE api_key_id = $1`, in.APIKey.ID, InFlightStatuses).Scan(&settled, &inFlight); err != nil {
					return err
				}
				if settled+inFlight+totalPrice > *in.APIKey.SpendLimitMicros {
					return apperr.SpendLimitExceeded()
				}
			}
		}

		// Balance check + atomic freeze.
		if wallet.Available < totalPrice {
			return apperr.InsufficientBalance()
		}
		newAvailable := wallet.Available - totalPrice
		newFrozen := wallet.Frozen + totalPrice
		if _, err := tx.Exec(ctx,
			`UPDATE wallets SET available_micros = $2, frozen_micros = $3, updated_at = now() WHERE user_id = $1`,
			in.UserID, newAvailable, newFrozen); err != nil {
			return err
		}

		taskID := uuid.NewString()
		freezeKey := "freeze:" + taskID
		if err := insertLedgerTx(ctx, tx, ledgerInsert{
			UserID:         in.UserID,
			Type:           "freeze",
			AvailableDelta: -totalPrice,
			FrozenDelta:    totalPrice,
			BalanceAvail:   newAvailable,
			BalanceFrozen:  newFrozen,
			ReferenceType:  "task",
			ReferenceID:    taskID,
			IdempotencyKey: &freezeKey,
		}); err != nil {
			return err
		}

		var apiKeyID *string
		if in.APIKey != nil {
			id := in.APIKey.ID
			apiKeyID = &id
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tasks (
				id, user_id, project_id, source, api_key_id, modality, model_id, model_version_id,
				model_snapshot, prompt, params, input_asset_ids, status, price_micros, settled_micros,
				currency, pricing_snapshot, provider_binding_id, supplier_id, channel_id, upstream_model_id,
				idempotency_key, request_hash
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7, $8,
				$9::jsonb, $10, $11::jsonb, $12::jsonb, 'queued', $13, 0,
				'USD', $14::jsonb, $15, $16, $17, $18,
				$19, $20
			)`,
			taskID, in.UserID, projectID, in.Source, apiKeyID, mv.Modality, mv.ModelID, mv.VersionID,
			string(modelSnapJSON), in.Prompt, string(paramsJSON), string(inputIDsJSON), totalPrice,
			string(pricingSnapJSON), binding.BindingID, binding.SupplierID, binding.ChannelID, binding.UpstreamModelID,
			idemKey, requestHash); err != nil {
			return err
		}
		if err := InsertTaskEvent(ctx, tx, taskID, TaskStatusQueued, "Task queued"); err != nil {
			return err
		}
		createdTaskID = taskID
		return nil
	})
	if err != nil {
		if database.IsUniqueViolation(err, "tasks_idem_uidx") && idemKey != nil {
			if task, found, lerr := s.lookupIdempotentTask(ctx, s.Pool, in.UserID, in.Source, *idemKey, requestHash); lerr != nil {
				return Task{}, false, lerr
			} else if found {
				return task, false, nil
			}
		}
		return Task{}, false, err
	}
	if replayed {
		task, err := s.loadTaskByID(ctx, replayTaskID)
		return task, false, err
	}
	task, err := s.loadTaskByID(ctx, createdTaskID)
	return task, true, err
}

// lookupIdempotentTask returns an existing task for (user, source, key) when
// found, or IDEMPOTENCY_CONFLICT when the stored request hash differs.
func (s *Service) lookupIdempotentTask(ctx context.Context, q database.DBTX, userID, source, key, requestHash string) (Task, bool, error) {
	var (
		id         string
		storedHash *string
	)
	err := q.QueryRow(ctx, `
		SELECT id::text, request_hash FROM tasks
		WHERE user_id = $1 AND source = $2 AND idempotency_key = $3`,
		userID, source, key).Scan(&id, &storedHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, false, nil
	}
	if err != nil {
		return Task{}, false, err
	}
	if storedHash == nil || *storedHash != requestHash {
		return Task{}, false, apperr.IdempotencyConflict()
	}
	task, err := s.loadTaskByID(ctx, id)
	if err != nil {
		return Task{}, false, err
	}
	return task, true, nil
}

// ledgerInsert is the low-level insert used when the wallet deltas were already
// applied by the caller (e.g. task freeze inside CreateTask).
type ledgerInsert struct {
	UserID         string
	Type           string
	AvailableDelta int64
	FrozenDelta    int64
	BalanceAvail   int64
	BalanceFrozen  int64
	ReferenceType  string
	ReferenceID    string
	IdempotencyKey *string
	Note           string
	CreatedBy      *string
}

func insertLedgerTx(ctx context.Context, q database.DBTX, e ledgerInsert) error {
	_, err := q.Exec(ctx, `
		INSERT INTO ledger_entries
			(user_id, type, available_delta_micros, frozen_delta_micros,
			 balance_after_available, balance_after_frozen,
			 reference_type, reference_id, idempotency_key, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		e.UserID, e.Type, e.AvailableDelta, e.FrozenDelta, e.BalanceAvail, e.BalanceFrozen,
		e.ReferenceType, e.ReferenceID, e.IdempotencyKey, e.Note, e.CreatedBy)
	return err
}

// InsertTaskEvent appends a task_events row.
func InsertTaskEvent(ctx context.Context, q database.DBTX, taskID, status, message string) error {
	_, err := q.Exec(ctx, `INSERT INTO task_events (task_id, status, message) VALUES ($1, $2, $3)`, taskID, status, message)
	return err
}

type taskRow struct {
	ID             string
	UserID         string
	Status         string
	Modality       string
	Source         string
	ProjectID      *string
	ModelID        string
	ModelVersionID string
	ModelSnapshot  []byte
	Prompt         string
	Params         []byte
	InputAssetIDs  []byte
	PriceMicros    int64
	SettledMicros  int64
	Currency       string
	ErrorCode      *string
	ErrorMessage   *string
	CreatedAt      time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
}

const taskColumns = `id::text, user_id::text, status, modality, source, project_id::text,
	model_id::text, model_version_id::text, COALESCE(model_snapshot, '{}'::jsonb), prompt,
	COALESCE(params, '{}'::jsonb), COALESCE(input_asset_ids, '[]'::jsonb),
	price_micros, settled_micros, currency, error_code, error_message,
	created_at, started_at, finished_at`

func scanTaskRow(row pgx.Row) (taskRow, error) {
	var t taskRow
	err := row.Scan(&t.ID, &t.UserID, &t.Status, &t.Modality, &t.Source, &t.ProjectID,
		&t.ModelID, &t.ModelVersionID, &t.ModelSnapshot, &t.Prompt, &t.Params, &t.InputAssetIDs,
		&t.PriceMicros, &t.SettledMicros, &t.Currency, &t.ErrorCode, &t.ErrorMessage,
		&t.CreatedAt, &t.StartedAt, &t.FinishedAt)
	if err != nil {
		return taskRow{}, err
	}
	t.CreatedAt = utc(t.CreatedAt)
	t.StartedAt = utcPtr(t.StartedAt)
	t.FinishedAt = utcPtr(t.FinishedAt)
	return t, nil
}

// loadTasks converts task rows into Task JSON objects with outputs and fresh
// signed content URLs, preserving the order of ids.
func (s *Service) loadTasks(ctx context.Context, q database.DBTX, ids []string) ([]Task, error) {
	out := make([]Task, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]taskRow, len(ids))
	for rows.Next() {
		t, err := scanTaskRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		byID[t.ID] = t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	outputsByTask := make(map[string][]TaskOutput, len(ids))
	orows, err := q.Query(ctx, `
		SELECT o.task_id::text, o.asset_id::text, a.kind, a.filename, a.content_type
		FROM task_outputs o
		JOIN assets a ON a.id = o.asset_id
		WHERE o.task_id = ANY($1::uuid[])
		ORDER BY o.task_id, o.sort_order ASC, o.asset_id ASC`, ids)
	if err != nil {
		return nil, err
	}
	for orows.Next() {
		var (
			taskID  string
			assetID string
			kind    string
			fname   string
			ct      string
		)
		if err := orows.Scan(&taskID, &assetID, &kind, &fname, &ct); err != nil {
			orows.Close()
			return nil, err
		}
		taskRow, ok := byID[taskID]
		if !ok {
			continue
		}
		outputsByTask[taskID] = append(outputsByTask[taskID], TaskOutput{
			AssetID:     assetID,
			Kind:        kind,
			Filename:    fname,
			ContentType: ct,
			URL:         s.SignedURL(assetID, taskRow.UserID),
		})
	}
	orows.Close()
	if err := orows.Err(); err != nil {
		return nil, err
	}

	for _, id := range ids {
		t, ok := byID[id]
		if !ok {
			continue
		}
		var snap ModelSnapshot
		if len(t.ModelSnapshot) > 0 {
			_ = json.Unmarshal(t.ModelSnapshot, &snap)
		}
		if snap.ModelSlug == "" && snap.ModelName == "" && snap.ModelVersion == "" {
			// Fall back to ids if the snapshot is missing/corrupt.
			snap.ModelID = t.ModelID
			snap.ModelVersionID = t.ModelVersionID
		}
		params := map[string]any{}
		if len(t.Params) > 0 {
			_ = json.Unmarshal(t.Params, &params)
		}
		if params == nil {
			params = map[string]any{}
		}
		inputIDs := []string{}
		if len(t.InputAssetIDs) > 0 {
			_ = json.Unmarshal(t.InputAssetIDs, &inputIDs)
		}
		if inputIDs == nil {
			inputIDs = []string{}
		}
		outputs := outputsByTask[t.ID]
		if outputs == nil {
			outputs = []TaskOutput{}
		}
		task := Task{
			ID:                t.ID,
			Status:            t.Status,
			Modality:          t.Modality,
			Source:            t.Source,
			ProjectID:         t.ProjectID,
			ModelID:           t.ModelID,
			ModelVersionID:    t.ModelVersionID,
			ModelSlug:         snap.ModelSlug,
			ModelVersion:      snap.ModelVersion,
			ModelName:         snap.ModelName,
			ModelVersionLabel: snap.ModelVersionLabel,
			Prompt:            t.Prompt,
			Params:            params,
			InputAssetIDs:     inputIDs,
			PriceMicros:       t.PriceMicros,
			SettledMicros:     t.SettledMicros,
			Currency:          t.Currency,
			ErrorCode:         t.ErrorCode,
			ErrorMessage:      t.ErrorMessage,
			Outputs:           outputs,
			CreatedAt:         t.CreatedAt,
			StartedAt:         t.StartedAt,
			FinishedAt:        t.FinishedAt,
		}
		out = append(out, task)
	}
	return out, nil
}

func (s *Service) loadTaskByID(ctx context.Context, taskID string) (Task, error) {
	tasks, err := s.loadTasks(ctx, s.Pool, []string{taskID})
	if err != nil {
		return Task{}, err
	}
	if len(tasks) == 0 {
		return Task{}, notFound("task")
	}
	return tasks[0], nil
}

// TaskListFilter holds task list filters.
type TaskListFilter struct {
	ProjectID string
	Status    string
	Modality  string
}

// ListTasks lists the user's tasks (all sources), newest first.
func (s *Service) ListTasks(ctx context.Context, userID string, page Page, f TaskListFilter) (Paginated[Task], error) {
	out := Paginated[Task]{Items: make([]Task, 0), Page: page.Page, PageSize: page.PageSize}
	where := []string{"user_id = $1"}
	args := []any{userID}
	if v := strings.TrimSpace(f.ProjectID); v != "" {
		if _, err := uuid.Parse(v); err != nil {
			return out, apperr.Validation("project_id must be a valid UUID")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("project_id = $%d", len(args)))
	}
	if v := strings.TrimSpace(f.Status); v != "" {
		if !IsValidTaskStatus(v) {
			return out, apperr.Validation("invalid status")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if v := strings.TrimSpace(f.Modality); v != "" {
		if v != "image" && v != "video" {
			return out, apperr.Validation("modality must be image or video")
		}
		args = append(args, v)
		where = append(where, fmt.Sprintf("modality = $%d", len(args)))
	}
	whereSQL := strings.Join(where, " AND ")
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM tasks WHERE `+whereSQL, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	args = append(args, page.PageSize, page.Offset())
	rows, err := s.Pool.Query(ctx,
		`SELECT id::text FROM tasks WHERE `+whereSQL+
			fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)),
		args...)
	if err != nil {
		return out, err
	}
	ids := make([]string, 0, page.PageSize)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	items, err := s.loadTasks(ctx, s.Pool, ids)
	if err != nil {
		return out, err
	}
	out.Items = items
	return out, nil
}

// GetTask returns a task owned by the user.
func (s *Service) GetTask(ctx context.Context, userID, taskID string) (Task, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return Task{}, notFound("task")
	}
	var exists bool
	if err := s.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1 AND user_id = $2)`, taskID, userID).Scan(&exists); err != nil {
		return Task{}, err
	}
	if !exists {
		return Task{}, notFound("task")
	}
	return s.loadTaskByID(ctx, taskID)
}

// CancelTask cancels a pending/queued task owned by the user and refunds the
// frozen price. Other statuses return 409 TASK_NOT_CANCELABLE.
func (s *Service) CancelTask(ctx context.Context, userID, taskID string) (Task, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return Task{}, notFound("task")
	}
	err := database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var (
			status string
			price  int64
		)
		err := tx.QueryRow(ctx, `
			SELECT status, price_micros FROM tasks
			WHERE id = $1 AND user_id = $2
			FOR UPDATE`, taskID, userID).Scan(&status, &price)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("task")
		}
		if err != nil {
			return err
		}
		if status != TaskStatusPending && status != TaskStatusQueued {
			return apperr.TaskNotCancelable()
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tasks SET status = 'canceled', finished_at = now(), updated_at = now()
			WHERE id = $1`, taskID); err != nil {
			return err
		}
		refundKey := "refund:" + taskID
		if _, _, err := ApplyWalletEntry(ctx, tx, WalletEntryInput{
			UserID:         userID,
			Type:           "refund",
			AvailableDelta: price,
			FrozenDelta:    -price,
			ReferenceType:  "task",
			ReferenceID:    taskID,
			IdempotencyKey: &refundKey,
			Note:           "Task canceled",
		}); err != nil {
			if errors.Is(err, ErrWalletInsufficient) {
				return apperr.Internal("wallet invariant violated while refunding canceled task")
			}
			return err
		}
		return InsertTaskEvent(ctx, tx, taskID, TaskStatusCanceled, "Task canceled by user")
	})
	if err != nil {
		return Task{}, err
	}
	return s.loadTaskByID(ctx, taskID)
}

// ResolveTask resolves a verifying task as either "refund" (fail + refund the
// frozen amount) or "write_off" (fail without refund; the frozen amount is
// consumed via a settle-type ledger entry and settled_micros is set to price).
func (s *Service) ResolveTask(ctx context.Context, taskID, action, note string, actorID *string) (Task, error) {
	if action != "refund" && action != "write_off" {
		return Task{}, apperr.Validation("action must be refund or write_off")
	}
	if _, err := uuid.Parse(taskID); err != nil {
		return Task{}, notFound("task")
	}
	note = strings.TrimSpace(note)
	var actor *string
	if actorID != nil && strings.TrimSpace(*actorID) != "" {
		id := strings.TrimSpace(*actorID)
		var exists bool
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id::text = $1)`, id).Scan(&exists); err != nil {
			return Task{}, err
		}
		if exists {
			actor = &id
		}
	}
	err := database.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var (
			status string
			price  int64
			userID string
		)
		err := tx.QueryRow(ctx, `
			SELECT status, price_micros, user_id::text FROM tasks
			WHERE id = $1
			FOR UPDATE`, taskID).Scan(&status, &price, &userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("task")
		}
		if err != nil {
			return err
		}
		if status != TaskStatusVerifying {
			return apperr.InvalidTaskState("Only verifying tasks can be resolved")
		}
		switch action {
		case "refund":
			refundKey := "refund:" + taskID
			entryNote := "Admin resolve: refund"
			if note != "" {
				entryNote += " — " + note
			}
			if _, _, err := ApplyWalletEntry(ctx, tx, WalletEntryInput{
				UserID:         userID,
				Type:           "refund",
				AvailableDelta: price,
				FrozenDelta:    -price,
				ReferenceType:  "task",
				ReferenceID:    taskID,
				IdempotencyKey: &refundKey,
				Note:           entryNote,
				CreatedBy:      actor,
			}); err != nil {
				if errors.Is(err, ErrWalletInsufficient) {
					return apperr.Internal("wallet invariant violated while refunding task")
				}
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE tasks SET status = 'failed', finished_at = now(), updated_at = now()
				WHERE id = $1`, taskID); err != nil {
				return err
			}
			msg := "Resolved by admin: refund"
			if note != "" {
				msg += " — " + note
			}
			return InsertTaskEvent(ctx, tx, taskID, TaskStatusFailed, msg)
		case "write_off":
			// Write-off consumes the frozen amount without refunding it. We use a
			// settle-type ledger entry (frozen -price, available unchanged) and
			// mark settled_micros = price so accounting reflects the consumed funds.
			settleKey := "settle:" + taskID
			entryNote := "write-off"
			if note != "" {
				entryNote += ": " + note
			}
			if _, _, err := ApplyWalletEntry(ctx, tx, WalletEntryInput{
				UserID:         userID,
				Type:           "settle",
				AvailableDelta: 0,
				FrozenDelta:    -price,
				ReferenceType:  "task",
				ReferenceID:    taskID,
				IdempotencyKey: &settleKey,
				Note:           entryNote,
				CreatedBy:      actor,
			}); err != nil {
				if errors.Is(err, ErrWalletInsufficient) {
					return apperr.Internal("wallet invariant violated while writing off task")
				}
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE tasks
				SET status = 'failed', settled_micros = price_micros, finished_at = now(), updated_at = now()
				WHERE id = $1`, taskID); err != nil {
				return err
			}
			msg := "Resolved by admin: write-off"
			if note != "" {
				msg += " — " + note
			}
			return InsertTaskEvent(ctx, tx, taskID, TaskStatusFailed, msg)
		}
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	return s.loadTaskByID(ctx, taskID)
}
