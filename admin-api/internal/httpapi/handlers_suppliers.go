package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"mlrunai/admin-api/internal/cryptoutil"
)

type supplierInput struct {
	Name        *string         `json:"name"`
	Code        *string         `json:"code"`
	Protocol    *string         `json:"protocol"`
	BaseURL     *string         `json:"base_url"`
	APIKey      *string         `json:"api_key"`
	ExtraConfig json.RawMessage `json:"extra_config"`
	Status      *string         `json:"status"`
}

func (s *Server) getSupplierByID(ctx context.Context, id string) (*supplierRecord, error) {
	if !isUUID(id) {
		return nil, pgx.ErrNoRows
	}
	return scanSupplier(s.pool.QueryRow(ctx, `SELECT `+supplierSelectColumns+` FROM suppliers s WHERE s.id = $1`, id))
}

// handleListSuppliers implements GET /api/admin/suppliers.
func (s *Server) handleListSuppliers(c *gin.Context) {
	rows, err := s.pool.Query(c.Request.Context(),
		`SELECT `+supplierSelectColumns+` FROM suppliers s ORDER BY s.created_at DESC, s.id DESC`)
	if err != nil {
		writeInternal(c, err)
		return
	}
	defer rows.Close()

	items := make([]SupplierDTO, 0)
	for rows.Next() {
		rec, err := scanSupplier(rows)
		if err != nil {
			writeInternal(c, err)
			return
		}
		items = append(items, rec.SupplierDTO)
	}
	if err := rows.Err(); err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": items})
}

// handleCreateSupplier implements POST /api/admin/suppliers.
func (s *Server) handleCreateSupplier(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in supplierInput
	if !bindJSON(c, &in) {
		return
	}

	name, err := requiredTrimmed("name", derefStr(in.Name), 200)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	code, err := validateSlug("code", derefStr(in.Code))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	protocol, err := validateProtocol(derefStr(in.Protocol))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	baseURL, err := validateBaseURL(derefStr(in.BaseURL))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	extraConfig, err := validateJSONObjectField("extra_config", in.ExtraConfig, json.RawMessage("{}"))
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	status := "active"
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if !validSupplierStatuses[v] {
			writeValidation(c, "status must be one of active, disabled")
			return
		}
		status = v
	}

	encrypted, masked := "", ""
	if apiKey := strings.TrimSpace(derefStr(in.APIKey)); apiKey != "" {
		enc, err := cryptoutil.EncryptString(cryptoutil.DeriveKey(s.cfg.ConfigEncryptionKey), apiKey)
		if err != nil {
			writeInternal(c, err)
			return
		}
		encrypted, masked = enc, cryptoutil.MaskSecret(apiKey)
	}

	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO suppliers (name, code, protocol, base_url, api_key_encrypted, api_key_masked, extra_config, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)
		RETURNING id`,
		name, code, protocol, baseURL, encrypted, masked, string(extraConfig), status,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a supplier with this code already exists")
			return
		}
		writeInternal(c, err)
		return
	}

	rec, err := s.getSupplierByID(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "supplier.create", "supplier", id, map[string]any{
		"name":        rec.Name,
		"code":        rec.Code,
		"protocol":    rec.Protocol,
		"has_api_key": rec.HasAPIKey,
		"status":      rec.Status,
	})
	writeData(c, http.StatusCreated, rec.SupplierDTO)
}

// handleUpdateSupplier implements PATCH /api/admin/suppliers/:id.
func (s *Server) handleUpdateSupplier(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in supplierInput
	if !bindJSON(c, &in) {
		return
	}

	cur, err := s.getSupplierByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "supplier not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	var changed []string
	name := cur.Name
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
	code := cur.Code
	if in.Code != nil {
		v, err := validateSlug("code", *in.Code)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != code {
			code = v
			changed = append(changed, "code")
		}
	}
	protocol := cur.Protocol
	if in.Protocol != nil {
		v, err := validateProtocol(*in.Protocol)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != protocol {
			protocol = v
			changed = append(changed, "protocol")
		}
	}
	baseURL := cur.BaseURL
	if in.BaseURL != nil {
		v, err := validateBaseURL(*in.BaseURL)
		if err != nil {
			writeValidation(c, err.Error())
			return
		}
		if v != baseURL {
			baseURL = v
			changed = append(changed, "base_url")
		}
	}
	extraConfig, err := validateJSONObjectField("extra_config", in.ExtraConfig, cur.ExtraConfig)
	if err != nil {
		writeValidation(c, err.Error())
		return
	}
	if !bytes.Equal(bytes.TrimSpace(extraConfig), bytes.TrimSpace(cur.ExtraConfig)) {
		changed = append(changed, "extra_config")
	}
	status := cur.Status
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if !validSupplierStatuses[v] {
			writeValidation(c, "status must be one of active, disabled")
			return
		}
		if v != status {
			status = v
			changed = append(changed, "status")
		}
	}

	encrypted, masked := cur.APIKeyEncrypted, cur.APIKeyMasked
	keyRotated := false
	if in.APIKey != nil {
		if apiKey := strings.TrimSpace(*in.APIKey); apiKey != "" {
			enc, err := cryptoutil.EncryptString(cryptoutil.DeriveKey(s.cfg.ConfigEncryptionKey), apiKey)
			if err != nil {
				writeInternal(c, err)
				return
			}
			encrypted, masked = enc, cryptoutil.MaskSecret(apiKey)
			keyRotated = true
			changed = append(changed, "api_key")
		}
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE suppliers
		SET name = $2, code = $3, protocol = $4, base_url = $5,
		    api_key_encrypted = $6, api_key_masked = $7, extra_config = $8::jsonb,
		    status = $9, updated_at = now()
		WHERE id = $1`,
		cur.ID, name, code, protocol, baseURL, encrypted, masked, string(extraConfig), status)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a supplier with this code already exists")
			return
		}
		writeInternal(c, err)
		return
	}

	rec, err := s.getSupplierByID(ctx, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	meta := map[string]any{
		"name":        rec.Name,
		"code":        rec.Code,
		"fields":      nonNilStrings(changed),
		"key_rotated": keyRotated,
	}
	s.writeAudit(ctx, actor, "supplier.update", "supplier", rec.ID, meta)
	writeData(c, http.StatusOK, rec.SupplierDTO)
}

// handleDeleteSupplier implements DELETE /api/admin/suppliers/:id.
func (s *Server) handleDeleteSupplier(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	cur, err := s.getSupplierByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "supplier not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	tag, err := s.pool.Exec(ctx, `
		DELETE FROM suppliers s
		WHERE s.id = $1 AND NOT EXISTS (SELECT 1 FROM channels c WHERE c.supplier_id = s.id)`, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	if tag.RowsAffected() == 0 {
		// Either channels exist (in-use) or the row was deleted concurrently.
		var one int
		err := s.pool.QueryRow(ctx, `SELECT 1 FROM suppliers WHERE id = $1`, cur.ID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			writeNotFound(c, "supplier not found")
			return
		}
		if err != nil {
			writeInternal(c, err)
			return
		}
		writeError(c, http.StatusConflict, "SUPPLIER_IN_USE", "supplier still has channels; delete its channels first")
		return
	}
	s.writeAudit(ctx, actor, "supplier.delete", "supplier", cur.ID, map[string]any{
		"name": cur.Name,
		"code": cur.Code,
	})
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
