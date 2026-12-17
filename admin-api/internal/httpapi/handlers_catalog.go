package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

// ---- Load helpers ----------------------------------------------------------

func uuidPlaceholders(ids []string) (string, []any) {
	parts := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	return strings.Join(parts, ", "), args
}

// loadPriceRules returns price rules grouped by model_version_id.
func (s *Server) loadPriceRules(ctx context.Context, versionIDs []string) (map[string][]PriceRuleDTO, error) {
	out := map[string][]PriceRuleDTO{}
	if len(versionIDs) == 0 {
		return out, nil
	}
	ph, args := uuidPlaceholders(versionIDs)
	rows, err := s.pool.Query(ctx, `
		SELECT model_version_id, param_key, param_value, price_micros
		FROM price_rules WHERE model_version_id IN (`+ph+`)
		ORDER BY param_key ASC, param_value ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var versionID string
		var r PriceRuleDTO
		if err := rows.Scan(&versionID, &r.ParamKey, &r.ParamValue, &r.PriceMicros); err != nil {
			return nil, err
		}
		out[versionID] = append(out[versionID], r)
	}
	return out, rows.Err()
}

// loadBindings returns enriched bindings grouped by model_version_id.
func (s *Server) loadBindings(ctx context.Context, versionIDs []string) (map[string][]BindingDTO, error) {
	out := map[string][]BindingDTO{}
	if len(versionIDs) == 0 {
		return out, nil
	}
	ph, args := uuidPlaceholders(versionIDs)
	rows, err := s.pool.Query(ctx,
		`SELECT `+bindingSelectColumns+bindingFrom+` WHERE b.model_version_id IN (`+ph+`)
		ORDER BY b.created_at ASC, b.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		b, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		out[b.ModelVersionID] = append(out[b.ModelVersionID], *b)
	}
	return out, rows.Err()
}

// loadVersionsByModels returns versions ordered by created_at ASC with price
// rules and bindings attached.
func (s *Server) loadVersionsByModels(ctx context.Context, modelIDs []string) ([]VersionDTO, error) {
	versions := make([]VersionDTO, 0)
	if len(modelIDs) == 0 {
		return versions, nil
	}
	ph, args := uuidPlaceholders(modelIDs)
	rows, err := s.pool.Query(ctx,
		`SELECT `+versionSelectColumns+` FROM model_versions mv
		WHERE mv.model_id IN (`+ph+`) ORDER BY mv.created_at ASC, mv.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		versions = append(versions, *v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(versions) == 0 {
		return versions, nil
	}

	versionIDs := make([]string, len(versions))
	for i, v := range versions {
		versionIDs[i] = v.ID
	}
	rules, err := s.loadPriceRules(ctx, versionIDs)
	if err != nil {
		return nil, err
	}
	bindings, err := s.loadBindings(ctx, versionIDs)
	if err != nil {
		return nil, err
	}
	for i := range versions {
		if pr, ok := rules[versions[i].ID]; ok {
			versions[i].PriceRules = pr
		}
		if bs, ok := bindings[versions[i].ID]; ok {
			versions[i].Bindings = bs
		}
	}
	return versions, nil
}

// loadModels loads all models (or a single one when onlyID is set) with nested
// versions, price rules and bindings. Models are sorted by display_order ASC,
// created_at ASC.
func (s *Server) loadModels(ctx context.Context, onlyID string) ([]ModelDTO, error) {
	query := `SELECT id, slug, name, vendor, modality, description, display_order, status, created_at, updated_at FROM models`
	args := []any{}
	if onlyID != "" {
		query += ` WHERE id = $1`
		args = append(args, onlyID)
	}
	query += ` ORDER BY display_order ASC, created_at ASC, id ASC`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	models := make([]ModelDTO, 0)
	modelIndex := map[string]int{}
	for rows.Next() {
		var m ModelDTO
		if err := rows.Scan(
			&m.ID, &m.Slug, &m.Name, &m.Vendor, &m.Modality, &m.Description,
			&m.DisplayOrder, &m.Status, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		m.CreatedAt = utc(m.CreatedAt)
		m.UpdatedAt = utc(m.UpdatedAt)
		m.Versions = make([]VersionDTO, 0)
		modelIndex[m.ID] = len(models)
		models = append(models, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(models) == 0 {
		return models, nil
	}

	modelIDs := make([]string, len(models))
	for i, m := range models {
		modelIDs[i] = m.ID
	}
	versions, err := s.loadVersionsByModels(ctx, modelIDs)
	if err != nil {
		return nil, err
	}
	for _, v := range versions {
		if idx, ok := modelIndex[v.ModelID]; ok {
			models[idx].Versions = append(models[idx].Versions, v)
		}
	}
	return models, nil
}

func (s *Server) loadModelByID(ctx context.Context, id string) (*ModelDTO, error) {
	if !isUUID(id) {
		return nil, pgx.ErrNoRows
	}
	models, err := s.loadModels(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, pgx.ErrNoRows
	}
	return &models[0], nil
}

func (s *Server) loadVersionByID(ctx context.Context, id string) (*VersionDTO, error) {
	if !isUUID(id) {
		return nil, pgx.ErrNoRows
	}
	v, err := scanVersion(s.pool.QueryRow(ctx,
		`SELECT `+versionSelectColumns+` FROM model_versions mv WHERE mv.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rules, err := s.loadPriceRules(ctx, []string{v.ID})
	if err != nil {
		return nil, err
	}
	if pr, ok := rules[v.ID]; ok {
		v.PriceRules = pr
	}
	bindings, err := s.loadBindings(ctx, []string{v.ID})
	if err != nil {
		return nil, err
	}
	if bs, ok := bindings[v.ID]; ok {
		v.Bindings = bs
	}
	return v, nil
}

func (s *Server) loadBindingByID(ctx context.Context, id string) (*BindingDTO, error) {
	if !isUUID(id) {
		return nil, pgx.ErrNoRows
	}
	return scanBinding(s.pool.QueryRow(ctx,
		`SELECT `+bindingSelectColumns+bindingFrom+` WHERE b.id = $1`, id))
}

// ---- Models ----------------------------------------------------------------

type modelCreateInput struct {
	Slug         *string `json:"slug"`
	Name         *string `json:"name"`
	Vendor       *string `json:"vendor"`
	Modality     *string `json:"modality"`
	Description  *string `json:"description"`
	DisplayOrder *int    `json:"display_order"`
	Status       *string `json:"status"`
}

type modelPatchInput struct {
	Slug         *string `json:"slug"`
	Name         *string `json:"name"`
	Vendor       *string `json:"vendor"`
	Modality     *string `json:"modality"`
	Description  *string `json:"description"`
	DisplayOrder *int    `json:"display_order"`
	Status       *string `json:"status"`
}

// handleListModels implements GET /api/admin/models.
func (s *Server) handleListModels(c *gin.Context) {
	models, err := s.loadModels(c.Request.Context(), "")
	if err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": models})
}

// handleCreateModel implements POST /api/admin/models.
func (s *Server) handleCreateModel(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in modelCreateInput
	if !bindJSON(c, &in) {
		return
	}

	slug, err := validateSlug("slug", derefStr(in.Slug))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	name, err := requiredTrimmed("name", derefStr(in.Name), 200)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	vendor, err := requiredTrimmed("vendor", derefStr(in.Vendor), 200)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	modality := strings.TrimSpace(derefStr(in.Modality))
	if !validModalities[modality] {
		writeValidation(c, "modality must be one of image, video")
		return
	}
	description := derefStr(in.Description)
	displayOrder := 0
	if in.DisplayOrder != nil {
		if err := int32Range("display_order", *in.DisplayOrder); err != nil {
			writeValidation(c, err.Error())
			return
		}
		displayOrder = *in.DisplayOrder
	}
	status := "active"
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if !validModelStatuses[v] {
			writeValidation(c, "status must be one of active, archived")
			return
		}
		status = v
	}

	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO models (slug, name, vendor, modality, description, display_order, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		slug, name, vendor, modality, description, displayOrder, status,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a model with this slug already exists")
			return
		}
		writeInternal(c, err)
		return
	}

	m, err := s.loadModelByID(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "model.create", "model", id, map[string]any{
		"slug":     m.Slug,
		"name":     m.Name,
		"modality": m.Modality,
		"status":   m.Status,
	})
	writeData(c, http.StatusCreated, m)
}

// handleUpdateModel implements PATCH /api/admin/models/:id.
func (s *Server) handleUpdateModel(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in modelPatchInput
	if !bindJSON(c, &in) {
		return
	}
	id := c.Param("id")
	if !isUUID(id) {
		writeNotFound(c, "model not found")
		return
	}

	var (
		slug, name, vendor, modality, description, status string
		displayOrder                                      int
	)
	err := s.pool.QueryRow(ctx, `
		SELECT slug, name, vendor, modality, description, display_order, status
		FROM models WHERE id = $1`, id).
		Scan(&slug, &name, &vendor, &modality, &description, &displayOrder, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "model not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	var changed []string
	if in.Slug != nil {
		v, err := validateSlug("slug", *in.Slug)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != slug {
			slug = v
			changed = append(changed, "slug")
		}
	}
	if in.Name != nil {
		v, err := requiredTrimmed("name", *in.Name, 200)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != name {
			name = v
			changed = append(changed, "name")
		}
	}
	if in.Vendor != nil {
		v, err := requiredTrimmed("vendor", *in.Vendor, 200)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != vendor {
			vendor = v
			changed = append(changed, "vendor")
		}
	}
	if in.Modality != nil {
		v := strings.TrimSpace(*in.Modality)
		if !validModalities[v] {
			writeValidation(c, "modality must be one of image, video")
			return
		}
		if v != modality {
			modality = v
			changed = append(changed, "modality")
		}
	}
	if in.Description != nil && *in.Description != description {
		description = *in.Description
		changed = append(changed, "description")
	}
	if in.DisplayOrder != nil {
		if err := int32Range("display_order", *in.DisplayOrder); err != nil {
			writeValidation(c, err.Error())
			return
		}
		if *in.DisplayOrder != displayOrder {
			displayOrder = *in.DisplayOrder
			changed = append(changed, "display_order")
		}
	}
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if !validModelStatuses[v] {
			writeValidation(c, "status must be one of active, archived")
			return
		}
		if v != status {
			status = v
			changed = append(changed, "status")
		}
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE models
		SET slug = $2, name = $3, vendor = $4, modality = $5, description = $6, display_order = $7, status = $8, updated_at = now()
		WHERE id = $1`,
		id, slug, name, vendor, modality, description, displayOrder, status)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a model with this slug already exists")
			return
		}
		writeInternal(c, err)
		return
	}

	m, err := s.loadModelByID(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "model.update", "model", id, map[string]any{
		"slug":   m.Slug,
		"fields": nonNilStrings(changed),
	})
	writeData(c, http.StatusOK, m)
}

// ---- Versions --------------------------------------------------------------

type versionCreateInput struct {
	Version         *string         `json:"version"`
	Label           *string         `json:"label"`
	Capabilities    json.RawMessage `json:"capabilities"`
	ParamSchema     json.RawMessage `json:"param_schema"`
	BasePriceMicros *int64          `json:"base_price_micros"`
	Status          *string         `json:"status"`
}

type versionPatchInput struct {
	Label           *string         `json:"label"`
	Capabilities    json.RawMessage `json:"capabilities"`
	ParamSchema     json.RawMessage `json:"param_schema"`
	BasePriceMicros *int64          `json:"base_price_micros"`
	Status          *string         `json:"status"`
}

func resolveParamSchemaField(raw json.RawMessage, fallback json.RawMessage) (json.RawMessage, error) {
	t := presentJSON(raw)
	if t == nil {
		return fallback, nil
	}
	return validateParamSchema(t)
}

// handleCreateVersion implements POST /api/admin/models/:id/versions.
func (s *Server) handleCreateVersion(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	modelID := c.Param("id")
	if !isUUID(modelID) {
		writeNotFound(c, "model not found")
		return
	}
	var in versionCreateInput
	if !bindJSON(c, &in) {
		return
	}

	version, err := requiredTrimmed("version", derefStr(in.Version), 100)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	label, err := requiredTrimmed("label", derefStr(in.Label), 200)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	capabilities, err := validateJSONObjectField("capabilities", in.Capabilities, json.RawMessage("{}"))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	paramSchema, err := resolveParamSchemaField(in.ParamSchema, json.RawMessage("[]"))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	basePrice := int64(0)
	if in.BasePriceMicros != nil {
		if *in.BasePriceMicros < 0 {
			writeValidation(c, "base_price_micros must be greater than or equal to 0")
			return
		}
		basePrice = *in.BasePriceMicros
	}
	status := "draft"
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if !validVersionStatuses[v] {
			writeValidation(c, "status must be one of draft, active, archived")
			return
		}
		status = v
	}

	var one int
	err = s.pool.QueryRow(ctx, `SELECT 1 FROM models WHERE id = $1`, modelID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "model not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO model_versions (model_id, version, label, capabilities, param_schema, base_price_micros, status)
		VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, $7) RETURNING id`,
		modelID, version, label, string(capabilities), string(paramSchema), basePrice, status,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a version with this value already exists for the model")
			return
		}
		writeInternal(c, err)
		return
	}

	v, err := s.loadVersionByID(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "version.create", "model_version", id, map[string]any{
		"model_id": modelID,
		"version":  v.Version,
		"label":    v.Label,
		"status":   v.Status,
	})
	writeData(c, http.StatusCreated, v)
}

// handleUpdateVersion implements PATCH /api/admin/versions/:id.
func (s *Server) handleUpdateVersion(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in versionPatchInput
	if !bindJSON(c, &in) {
		return
	}

	cur, err := s.loadVersionByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "version not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	var changed []string
	label := cur.Label
	if in.Label != nil {
		v, err := requiredTrimmed("label", *in.Label, 200)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != label {
			label = v
			changed = append(changed, "label")
		}
	}
	capabilities := cur.Capabilities
	if raw := presentJSON(in.Capabilities); raw != nil {
		if !isJSONObject(raw) {
			writeValidation(c, "capabilities must be a JSON object")
			return
		}
		if string(raw) != string(cur.Capabilities) {
			capabilities = raw
			changed = append(changed, "capabilities")
		}
	}
	paramSchema := cur.ParamSchema
	if raw := presentJSON(in.ParamSchema); raw != nil {
		validated, err := validateParamSchema(raw)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		paramSchema = validated
		changed = append(changed, "param_schema")
	}
	basePrice := cur.BasePriceMicros
	if in.BasePriceMicros != nil {
		if *in.BasePriceMicros < 0 {
			writeValidation(c, "base_price_micros must be greater than or equal to 0")
			return
		}
		if *in.BasePriceMicros != basePrice {
			basePrice = *in.BasePriceMicros
			changed = append(changed, "base_price_micros")
		}
	}
	status := cur.Status
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if !validVersionStatuses[v] {
			writeValidation(c, "status must be one of draft, active, archived")
			return
		}
		if v != status {
			status = v
			changed = append(changed, "status")
		}
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE model_versions
		SET label = $2, capabilities = $3::jsonb, param_schema = $4::jsonb,
		    base_price_micros = $5, status = $6, updated_at = now()
		WHERE id = $1`,
		cur.ID, label, string(capabilities), string(paramSchema), basePrice, status)
	if err != nil {
		writeInternal(c, err)
		return
	}

	v, err := s.loadVersionByID(ctx, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "version.update", "model_version", v.ID, map[string]any{
		"model_id": v.ModelID,
		"version":  v.Version,
		"fields":   nonNilStrings(changed),
	})
	writeData(c, http.StatusOK, v)
}

// ---- Price rules -----------------------------------------------------------

type priceRuleInput struct {
	ParamKey    *string `json:"param_key"`
	ParamValue  *string `json:"param_value"`
	PriceMicros *int64  `json:"price_micros"`
}

type priceRulesInput struct {
	Rules []priceRuleInput `json:"rules"`
}

type validatedRule struct {
	key, value string
	price      int64
}

// handlePutPriceRules implements PUT /api/admin/versions/:id/price-rules.
func (s *Server) handlePutPriceRules(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in priceRulesInput
	if !bindJSON(c, &in) {
		return
	}
	if in.Rules == nil {
		writeValidation(c, "rules is required")
		return
	}

	versionID := c.Param("id")
	cur, err := s.loadVersionByID(ctx, versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "version not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	rules := make([]validatedRule, 0, len(in.Rules))
	seen := make(map[string]bool, len(in.Rules))
	for i, r := range in.Rules {
		key := strings.TrimSpace(derefStr(r.ParamKey))
		if key == "" {
			writeValidation(c, fmt.Sprintf("rules[%d].param_key is required", i))
			return
		}
		if utf8.RuneCountInString(key) > 100 {
			writeValidation(c, fmt.Sprintf("rules[%d].param_key must be at most 100 characters", i))
			return
		}
		value := derefStr(r.ParamValue)
		if strings.TrimSpace(value) == "" {
			writeValidation(c, fmt.Sprintf("rules[%d].param_value is required", i))
			return
		}
		if utf8.RuneCountInString(value) > 200 {
			writeValidation(c, fmt.Sprintf("rules[%d].param_value must be at most 200 characters", i))
			return
		}
		if r.PriceMicros == nil {
			writeValidation(c, fmt.Sprintf("rules[%d].price_micros is required", i))
			return
		}
		if *r.PriceMicros < 0 {
			writeValidation(c, fmt.Sprintf("rules[%d].price_micros must be greater than or equal to 0", i))
			return
		}
		dedupe := key + "\x00" + value
		if seen[dedupe] {
			writeValidation(c, fmt.Sprintf("rules[%d] duplicates param_key %q with param_value %q", i, key, value))
			return
		}
		seen[dedupe] = true
		rules = append(rules, validatedRule{key: key, value: value, price: *r.PriceMicros})
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(c, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM price_rules WHERE model_version_id = $1`, cur.ID); err != nil {
		writeInternal(c, err)
		return
	}
	for _, r := range rules {
		if _, err := tx.Exec(ctx, `
			INSERT INTO price_rules (model_version_id, param_key, param_value, price_micros)
			VALUES ($1, $2, $3, $4)`, cur.ID, r.key, r.value, r.price); err != nil {
			writeInternal(c, err)
			return
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE model_versions SET updated_at = now() WHERE id = $1`, cur.ID); err != nil {
		writeInternal(c, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(c, err)
		return
	}

	v, err := s.loadVersionByID(ctx, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "version.price_rules", "model_version", v.ID, map[string]any{
		"model_id":    v.ModelID,
		"version":     v.Version,
		"rules_count": len(v.PriceRules),
	})
	writeData(c, http.StatusOK, v)
}

// ---- Bindings --------------------------------------------------------------

type bindingCreateInput struct {
	ChannelID       *string `json:"channel_id"`
	UpstreamModelID *string `json:"upstream_model_id"`
	Weight          *int    `json:"weight"`
	Priority        *int    `json:"priority"`
	Enabled         *bool   `json:"enabled"`
}

type bindingPatchInput struct {
	UpstreamModelID *string `json:"upstream_model_id"`
	Weight          *int    `json:"weight"`
	Priority        *int    `json:"priority"`
	Enabled         *bool   `json:"enabled"`
}

func bindingWeight(input *int, fallback int) (int, error) {
	if input == nil {
		return fallback, nil
	}
	if *input < 1 || *input > 10000 {
		return 0, fmt.Errorf("weight must be between 1 and 10000")
	}
	return *input, nil
}

// handleCreateBinding implements POST /api/admin/versions/:id/bindings.
func (s *Server) handleCreateBinding(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in bindingCreateInput
	if !bindJSON(c, &in) {
		return
	}

	versionID := c.Param("id")
	if !isUUID(versionID) {
		writeNotFound(c, "version not found")
		return
	}
	var one int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM model_versions WHERE id = $1`, versionID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "version not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	channelID := strings.TrimSpace(derefStr(in.ChannelID))
	if !isUUID(channelID) {
		writeValidation(c, "channel_id must be a valid UUID")
		return
	}
	err = s.pool.QueryRow(ctx, `SELECT 1 FROM channels WHERE id = $1`, channelID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		writeValidation(c, "channel_id does not exist")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}
	upstreamModelID, err := requiredTrimmed("upstream_model_id", derefStr(in.UpstreamModelID), 200)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	priority := 0
	if in.Priority != nil {
		if err := int32Range("priority", *in.Priority); err != nil {
			writeValidation(c, err.Error())
			return
		}
		priority = *in.Priority
	}
	weight, err := bindingWeight(in.Weight, 100)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	enabled := derefBool(in.Enabled, true)

	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO model_bindings (model_version_id, channel_id, upstream_model_id, priority, enabled, weight)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		versionID, channelID, upstreamModelID, priority, enabled, weight,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a binding for this version, channel and upstream model already exists")
			return
		}
		writeInternal(c, err)
		return
	}

	b, err := s.loadBindingByID(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "binding.create", "binding", id, map[string]any{
		"model_version_id":  versionID,
		"channel_id":        channelID,
		"upstream_model_id": b.UpstreamModelID,
		"priority":          b.Priority,
		"weight":            b.Weight,
		"enabled":           b.Enabled,
	})
	writeData(c, http.StatusCreated, b)
}

// handleUpdateBinding implements PATCH /api/admin/bindings/:id.
func (s *Server) handleUpdateBinding(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in bindingPatchInput
	if !bindJSON(c, &in) {
		return
	}

	cur, err := s.loadBindingByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "binding not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	var changed []string
	upstreamModelID := cur.UpstreamModelID
	if in.UpstreamModelID != nil {
		v, err := requiredTrimmed("upstream_model_id", *in.UpstreamModelID, 200)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != upstreamModelID {
			upstreamModelID = v
			changed = append(changed, "upstream_model_id")
		}
	}
	priority := cur.Priority
	if in.Priority != nil {
		if err := int32Range("priority", *in.Priority); err != nil {
			writeValidation(c, err.Error())
			return
		}
		if *in.Priority != priority {
			priority = *in.Priority
			changed = append(changed, "priority")
		}
	}
	weight, err := bindingWeight(in.Weight, cur.Weight)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	if weight != cur.Weight {
		changed = append(changed, "weight")
	}
	enabled := cur.Enabled
	if in.Enabled != nil && *in.Enabled != enabled {
		enabled = *in.Enabled
		changed = append(changed, "enabled")
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE model_bindings
		SET upstream_model_id = $2, priority = $3, enabled = $4, weight = $5, updated_at = now()
		WHERE id = $1`, cur.ID, upstreamModelID, priority, enabled, weight)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a binding for this version, channel and upstream model already exists")
			return
		}
		writeInternal(c, err)
		return
	}

	b, err := s.loadBindingByID(ctx, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "binding.update", "binding", b.ID, map[string]any{
		"model_version_id":  b.ModelVersionID,
		"channel_id":        b.ChannelID,
		"upstream_model_id": b.UpstreamModelID,
		"priority":          b.Priority,
		"weight":            b.Weight,
		"enabled":           b.Enabled,
		"fields":            nonNilStrings(changed),
	})
	writeData(c, http.StatusOK, b)
}

// handleDeleteBinding implements DELETE /api/admin/bindings/:id.
func (s *Server) handleDeleteBinding(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	cur, err := s.loadBindingByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "binding not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM model_bindings WHERE id = $1`, cur.ID); err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "binding.delete", "binding", cur.ID, map[string]any{
		"model_version_id":  cur.ModelVersionID,
		"channel_id":        cur.ChannelID,
		"upstream_model_id": cur.UpstreamModelID,
	})
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}
