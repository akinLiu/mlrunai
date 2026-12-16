package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/secure"
)

// APIKey is the public JSON representation of an API key (never includes the
// secret or its hash).
type APIKey struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Prefix           string     `json:"prefix"`
	Status           string     `json:"status"`
	AllowedModelIDs  []string   `json:"allowed_model_ids"`
	SpendLimitMicros *int64     `json:"spend_limit_micros"`
	LastUsedAt       *time.Time `json:"last_used_at"`
	CreatedAt        time.Time  `json:"created_at"`
	RevokedAt        *time.Time `json:"revoked_at"`
}

const apiKeyColumns = `id::text, name, prefix, status, allowed_model_ids, spend_limit_micros, last_used_at, created_at, revoked_at`

// AllowsModel reports whether this key may use the given model_version id.
func (k APIKey) AllowsModel(modelVersionID string) bool {
	if k.AllowedModelIDs == nil {
		return true
	}
	for _, id := range k.AllowedModelIDs {
		if id == modelVersionID {
			return true
		}
	}
	return false
}

// AllowedSet returns the allowed model version id set for catalog filtering, or
// nil when the key is unrestricted.
func (k APIKey) AllowedSet() map[string]struct{} {
	if k.AllowedModelIDs == nil {
		return nil
	}
	out := make(map[string]struct{}, len(k.AllowedModelIDs))
	for _, id := range k.AllowedModelIDs {
		out[id] = struct{}{}
	}
	return out
}

func parseAllowedModels(raw []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal(trimmed, &ids); err != nil {
		return nil, fmt.Errorf("allowed_model_ids must be an array of model version ids")
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

func scanAPIKey(row pgx.Row) (APIKey, error) {
	var (
		k          APIKey
		allowedRaw []byte
	)
	err := row.Scan(&k.ID, &k.Name, &k.Prefix, &k.Status, &allowedRaw, &k.SpendLimitMicros,
		&k.LastUsedAt, &k.CreatedAt, &k.RevokedAt)
	if err != nil {
		return APIKey{}, err
	}
	allowed, err := parseAllowedModels(allowedRaw)
	if err != nil {
		return APIKey{}, err
	}
	k.AllowedModelIDs = allowed
	k.LastUsedAt = utcPtr(k.LastUsedAt)
	k.RevokedAt = utcPtr(k.RevokedAt)
	k.CreatedAt = utc(k.CreatedAt)
	return k, nil
}

func marshalAllowedModels(ids []string) (any, error) {
	if ids == nil {
		return nil, nil
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// validateAllowedModelIDs verifies that every id is a valid UUID referencing an
// existing model version, deduplicating while preserving order.
func (s *Service) validateAllowedModelIDs(ctx context.Context, q database.DBTX, ids []string) ([]string, error) {
	if ids == nil {
		return nil, nil
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.ToLower(strings.TrimSpace(raw))
		if _, err := uuid.Parse(id); err != nil {
			return nil, apperr.Validation("allowed_model_ids must contain valid model version ids")
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return []string{}, nil
	}
	var count int
	if err := q.QueryRow(ctx,
		`SELECT count(*) FROM model_versions WHERE id = ANY($1::uuid[])`, out).Scan(&count); err != nil {
		return nil, err
	}
	if count != len(out) {
		return nil, apperr.Validation("allowed_model_ids references an unknown model version")
	}
	return out, nil
}

// ListAPIKeys returns the user's API keys, newest first.
func (s *Service) ListAPIKeys(ctx context.Context, userID string) ([]APIKey, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+apiKeyColumns+` FROM api_keys WHERE user_id = $1 ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]APIKey, 0)
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// GetAPIKey loads one API key owned by the user.
func (s *Service) GetAPIKey(ctx context.Context, userID, keyID string) (APIKey, error) {
	if _, err := uuid.Parse(keyID); err != nil {
		return APIKey{}, notFound("api key")
	}
	k, err := scanAPIKey(s.Pool.QueryRow(ctx,
		`SELECT `+apiKeyColumns+` FROM api_keys WHERE id = $1 AND user_id = $2`, keyID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, notFound("api key")
	}
	return k, err
}

// CreateAPIKeyInput is the input for creating an API key.
type CreateAPIKeyInput struct {
	Name             string
	AllowedModelIDs  []string // nil = unrestricted
	SpendLimitMicros *int64
}

// CreateAPIKey creates a key and returns it together with the one-time secret.
func (s *Service) CreateAPIKey(ctx context.Context, userID string, in CreateAPIKeyInput) (APIKey, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return APIKey{}, "", apperr.Validation("name is required")
	}
	if len(name) > 100 {
		return APIKey{}, "", apperr.Validation("name must be at most 100 characters")
	}
	if in.SpendLimitMicros != nil && *in.SpendLimitMicros < 0 {
		return APIKey{}, "", apperr.Validation("spend_limit_micros must be >= 0")
	}
	allowed, err := s.validateAllowedModelIDs(ctx, s.Pool, in.AllowedModelIDs)
	if err != nil {
		return APIKey{}, "", err
	}
	allowedVal, err := marshalAllowedModels(allowed)
	if err != nil {
		return APIKey{}, "", err
	}
	secret, err := secure.GenerateAPIKeySecret()
	if err != nil {
		return APIKey{}, "", err
	}
	prefix := secret
	if len(prefix) > 10 {
		prefix = prefix[:10]
	}
	keyHash := secure.SHA256Hex(secret)

	k, err := scanAPIKey(s.Pool.QueryRow(ctx, `
		INSERT INTO api_keys (user_id, name, prefix, key_hash, status, allowed_model_ids, spend_limit_micros)
		VALUES ($1, $2, $3, $4, 'active', $5::jsonb, $6)
		RETURNING `+apiKeyColumns,
		userID, name, prefix, keyHash, allowedVal, in.SpendLimitMicros))
	if err != nil {
		return APIKey{}, "", err
	}
	return k, secret, nil
}

// UpdateAPIKeyInput carries partial updates. RawMessage fields distinguish
// "absent" (nil / empty) from explicit JSON null (clear) and values.
type UpdateAPIKeyInput struct {
	Name             *string
	AllowedModelIDs  json.RawMessage
	SpendLimitMicros json.RawMessage
}

// UpdateAPIKey applies a partial update to an API key owned by the user.
func (s *Service) UpdateAPIKey(ctx context.Context, userID, keyID string, in UpdateAPIKeyInput) (APIKey, error) {
	if _, err := uuid.Parse(keyID); err != nil {
		return APIKey{}, notFound("api key")
	}
	sets := make([]string, 0, 3)
	args := make([]any, 0, 5)
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return APIKey{}, apperr.Validation("name cannot be empty")
		}
		if len(name) > 100 {
			return APIKey{}, apperr.Validation("name must be at most 100 characters")
		}
		sets = append(sets, "name = "+arg(name))
	}
	if len(in.AllowedModelIDs) > 0 {
		trimmed := bytes.TrimSpace(in.AllowedModelIDs)
		if bytes.Equal(trimmed, []byte("null")) {
			sets = append(sets, "allowed_model_ids = NULL")
		} else {
			var ids []string
			if err := json.Unmarshal(trimmed, &ids); err != nil {
				return APIKey{}, apperr.Validation("allowed_model_ids must be an array of model version ids or null")
			}
			validated, err := s.validateAllowedModelIDs(ctx, s.Pool, ids)
			if err != nil {
				return APIKey{}, err
			}
			b, err := json.Marshal(validated)
			if err != nil {
				return APIKey{}, err
			}
			sets = append(sets, "allowed_model_ids = "+arg(string(b))+"::jsonb")
		}
	}
	if len(in.SpendLimitMicros) > 0 {
		trimmed := bytes.TrimSpace(in.SpendLimitMicros)
		if bytes.Equal(trimmed, []byte("null")) {
			sets = append(sets, "spend_limit_micros = NULL")
		} else {
			var limit int64
			dec := json.NewDecoder(bytes.NewReader(trimmed))
			if err := dec.Decode(&limit); err != nil {
				return APIKey{}, apperr.Validation("spend_limit_micros must be an integer or null")
			}
			if limit < 0 {
				return APIKey{}, apperr.Validation("spend_limit_micros must be >= 0")
			}
			sets = append(sets, "spend_limit_micros = "+arg(limit))
		}
	}
	if len(sets) == 0 {
		return s.GetAPIKey(ctx, userID, keyID)
	}
	whereUser := arg(userID)
	whereID := arg(keyID)
	query := `UPDATE api_keys SET ` + strings.Join(sets, ", ") + ` WHERE id = ` + whereID + ` AND user_id = ` + whereUser + ` RETURNING ` + apiKeyColumns
	k, err := scanAPIKey(s.Pool.QueryRow(ctx, query, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, notFound("api key")
	}
	return k, err
}

// RevokeAPIKey marks a key as revoked.
func (s *Service) RevokeAPIKey(ctx context.Context, userID, keyID string) (APIKey, error) {
	if _, err := uuid.Parse(keyID); err != nil {
		return APIKey{}, notFound("api key")
	}
	k, err := scanAPIKey(s.Pool.QueryRow(ctx, `
		UPDATE api_keys
		SET status = 'revoked', revoked_at = COALESCE(revoked_at, now())
		WHERE id = $1 AND user_id = $2
		RETURNING `+apiKeyColumns, keyID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, notFound("api key")
	}
	return k, err
}

// AuthenticateAPIKey resolves a raw secret to an active key and active owner,
// updating last_used_at.
func (s *Service) AuthenticateAPIKey(ctx context.Context, secret string) (APIKey, User, error) {
	secret = strings.TrimSpace(secret)
	if !strings.HasPrefix(secret, "sk_live_") || len(secret) < 16 {
		return APIKey{}, User{}, apperr.InvalidAPIKey()
	}
	hash := secure.SHA256Hex(secret)
	var (
		k          APIKey
		allowedRaw []byte
		u          User
		userID     string
	)
	err := s.Pool.QueryRow(ctx, `
		SELECT k.id::text, k.name, k.prefix, k.status, k.allowed_model_ids, k.spend_limit_micros,
		       k.last_used_at, k.created_at, k.revoked_at, k.user_id::text,
		       u.email, u.name, u.role, u.status, u.email_verified_at, u.created_at
		FROM api_keys k
		JOIN users u ON u.id = k.user_id
		WHERE k.key_hash = $1`, hash).Scan(
		&k.ID, &k.Name, &k.Prefix, &k.Status, &allowedRaw, &k.SpendLimitMicros,
		&k.LastUsedAt, &k.CreatedAt, &k.RevokedAt, &userID,
		&u.Email, &u.Name, &u.Role, &u.Status, &u.EmailVerifiedAt, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, User{}, apperr.InvalidAPIKey()
	}
	if err != nil {
		return APIKey{}, User{}, err
	}
	allowed, err := parseAllowedModels(allowedRaw)
	if err != nil {
		return APIKey{}, User{}, err
	}
	k.AllowedModelIDs = allowed
	k.LastUsedAt = utcPtr(k.LastUsedAt)
	k.RevokedAt = utcPtr(k.RevokedAt)
	k.CreatedAt = utc(k.CreatedAt)
	u.ID = userID
	u.EmailVerifiedAt = utcPtr(u.EmailVerifiedAt)
	u.CreatedAt = utc(u.CreatedAt)
	if k.Status != "active" || k.RevokedAt != nil {
		return APIKey{}, User{}, apperr.InvalidAPIKey()
	}
	if u.Status != "active" {
		return APIKey{}, User{}, apperr.InvalidAPIKey()
	}
	now := s.now()
	if _, err := s.Pool.Exec(ctx, `UPDATE api_keys SET last_used_at = $2 WHERE id = $1`, k.ID, now); err != nil {
		s.Logger.Printf("api key last_used_at update failed: %v", err)
	} else {
		k.LastUsedAt = &now
	}
	return k, u, nil
}
