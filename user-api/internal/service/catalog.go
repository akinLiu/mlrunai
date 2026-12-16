package service

import (
	"bytes"
	"context"
	"encoding/json"

	"mlrunai/user-api/internal/pricing"
)

// CatalogVersion is a model version entry in the model catalog.
type CatalogVersion struct {
	ID              string              `json:"id"`
	Version         string              `json:"version"`
	Label           string              `json:"label"`
	Capabilities    json.RawMessage     `json:"capabilities"`
	ParamSchema     json.RawMessage     `json:"param_schema"`
	BasePriceMicros int64               `json:"base_price_micros"`
	PriceRules      []pricing.PriceRule `json:"price_rules"`
	Available       bool                `json:"available"`
}

// CatalogModel is a model entry in the model catalog.
type CatalogModel struct {
	ID           string           `json:"id"`
	Slug         string           `json:"slug"`
	Name         string           `json:"name"`
	Vendor       string           `json:"vendor"`
	Modality     string           `json:"modality"`
	Description  string           `json:"description"`
	DisplayOrder int              `json:"display_order"`
	Versions     []CatalogVersion `json:"versions"`
}

// Catalog returns active models with their active versions, price rules and
// availability (exists enabled binding -> enabled channel -> active supplier).
//
// When allowed is non-nil (API key with allowed_model_ids), only versions whose
// id is in the set are returned; models left with no versions are omitted.
func (s *Service) Catalog(ctx context.Context, allowed map[string]struct{}) ([]CatalogModel, error) {
	models := make([]CatalogModel, 0)
	modelIndex := make(map[string]int)

	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, slug, name, vendor, modality, description, display_order
		FROM models
		WHERE status = 'active'
		ORDER BY display_order ASC, created_at ASC, slug ASC`)
	if err != nil {
		return nil, err
	}
	modelIDs := make([]string, 0)
	for rows.Next() {
		var m CatalogModel
		if err := rows.Scan(&m.ID, &m.Slug, &m.Name, &m.Vendor, &m.Modality, &m.Description, &m.DisplayOrder); err != nil {
			rows.Close()
			return nil, err
		}
		m.Versions = make([]CatalogVersion, 0)
		modelIndex[m.ID] = len(models)
		models = append(models, m)
		modelIDs = append(modelIDs, m.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return models, nil
	}

	// Active versions of these models, with availability computed in SQL.
	vrows, err := s.Pool.Query(ctx, `
		SELECT mv.id::text, mv.model_id::text, mv.version, mv.label,
		       COALESCE(mv.capabilities, '{}'::jsonb),
		       COALESCE(mv.param_schema, '[]'::jsonb),
		       mv.base_price_micros,
		       EXISTS (
		         SELECT 1
		         FROM model_bindings b
		         JOIN channels c ON c.id = b.channel_id
		         JOIN suppliers s ON s.id = c.supplier_id
		         WHERE b.model_version_id = mv.id
		           AND b.enabled
		           AND c.enabled
		           AND s.status = 'active'
		       ) AS available
		FROM model_versions mv
		WHERE mv.model_id = ANY($1::uuid[])
		  AND mv.status = 'active'
		ORDER BY mv.created_at ASC, mv.version ASC`, modelIDs)
	if err != nil {
		return nil, err
	}
	versionIDs := make([]string, 0)
	versionIndex := make(map[string]struct {
		modelIdx int
		verIdx   int
	})
	for vrows.Next() {
		var (
			v         CatalogVersion
			modelID   string
			capsRaw   []byte
			schemaRaw []byte
		)
		if err := vrows.Scan(&v.ID, &modelID, &v.Version, &v.Label, &capsRaw, &schemaRaw, &v.BasePriceMicros, &v.Available); err != nil {
			vrows.Close()
			return nil, err
		}
		v.Capabilities = normalizeJSON(capsRaw, "{}")
		v.ParamSchema = normalizeJSON(schemaRaw, "[]")
		v.PriceRules = make([]pricing.PriceRule, 0)
		idx, ok := modelIndex[modelID]
		if !ok {
			continue
		}
		models[idx].Versions = append(models[idx].Versions, v)
		versionIndex[v.ID] = struct {
			modelIdx int
			verIdx   int
		}{idx, len(models[idx].Versions) - 1}
		versionIDs = append(versionIDs, v.ID)
	}
	vrows.Close()
	if err := vrows.Err(); err != nil {
		return nil, err
	}

	if len(versionIDs) > 0 {
		rrows, err := s.Pool.Query(ctx, `
			SELECT model_version_id::text, param_key, param_value, price_micros
			FROM price_rules
			WHERE model_version_id = ANY($1::uuid[])
			ORDER BY param_key ASC, param_value ASC`, versionIDs)
		if err != nil {
			return nil, err
		}
		for rrows.Next() {
			var (
				versionID string
				rule      pricing.PriceRule
			)
			if err := rrows.Scan(&versionID, &rule.ParamKey, &rule.ParamValue, &rule.PriceMicros); err != nil {
				rrows.Close()
				return nil, err
			}
			loc, ok := versionIndex[versionID]
			if !ok {
				continue
			}
			vv := &models[loc.modelIdx].Versions[loc.verIdx]
			vv.PriceRules = append(vv.PriceRules, rule)
		}
		rrows.Close()
		if err := rrows.Err(); err != nil {
			return nil, err
		}
	}

	if allowed != nil {
		filtered := make([]CatalogModel, 0, len(models))
		for _, m := range models {
			versions := make([]CatalogVersion, 0, len(m.Versions))
			for _, v := range m.Versions {
				if _, ok := allowed[v.ID]; ok {
					versions = append(versions, v)
				}
			}
			if len(versions) == 0 {
				continue
			}
			m.Versions = versions
			filtered = append(filtered, m)
		}
		return filtered, nil
	}
	return models, nil
}

func normalizeJSON(raw []byte, fallback string) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage(fallback)
	}
	return json.RawMessage(trimmed)
}
