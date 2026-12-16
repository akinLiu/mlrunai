package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
)

func (s *Server) listSettings(ctx context.Context) ([]SettingDTO, error) {
	rows, err := s.pool.Query(ctx, `SELECT key, value, updated_at FROM settings ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]SettingDTO, 0)
	for rows.Next() {
		var (
			it    SettingDTO
			value []byte
		)
		if err := rows.Scan(&it.Key, &value, &it.UpdatedAt); err != nil {
			return nil, err
		}
		it.Value = rawOrNull(value)
		it.UpdatedAt = utc(it.UpdatedAt)
		items = append(items, it)
	}
	return items, rows.Err()
}

// handleGetSettings implements GET /api/admin/settings.
func (s *Server) handleGetSettings(c *gin.Context) {
	items, err := s.listSettings(c.Request.Context())
	if err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": items})
}

// handlePatchSettings implements PATCH /api/admin/settings.
//
// The request body is a bare JSON object mapping setting keys to values. All
// keys and values are validated against the whitelist before any row is
// written; the update is applied atomically in a transaction and the full
// settings list is returned ordered by key.
func (s *Server) handlePatchSettings(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()

	raw, err := readJSONWithNumbers(c)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		writeValidation(c, "request body must be a JSON object mapping setting keys to values")
		return
	}

	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	validated := make(map[string]json.RawMessage, len(obj))
	for _, k := range keys {
		spec, known := settingSpecs[k]
		if !known {
			writeError(c, http.StatusBadRequest, "UNKNOWN_SETTING", fmt.Sprintf("unknown setting: %s", k))
			return
		}
		val, err := validateSettingValue(k, spec, obj[k])
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		validated[k] = val
	}

	if len(keys) > 0 {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			writeInternal(c, err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, k := range keys {
			if _, err := tx.Exec(ctx, `
				INSERT INTO settings (key, value, updated_at) VALUES ($1, $2::jsonb, now())
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`,
				k, string(validated[k])); err != nil {
				writeInternal(c, err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			writeInternal(c, err)
			return
		}
	}

	items, err := s.listSettings(ctx)
	if err != nil {
		writeInternal(c, err)
		return
	}
	if len(keys) > 0 {
		s.writeAudit(ctx, actor, "settings.update", "settings", "", map[string]any{"keys": keys})
	}
	writeData(c, http.StatusOK, gin.H{"items": items})
}
