package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type channelCreateInput struct {
	SupplierID     *string `json:"supplier_id"`
	Name           *string `json:"name"`
	Priority       *int    `json:"priority"`
	TimeoutSeconds *int    `json:"timeout_seconds"`
	MaxConcurrency *int    `json:"max_concurrency"`
	Enabled        *bool   `json:"enabled"`
}

type channelPatchInput struct {
	Name           *string `json:"name"`
	Priority       *int    `json:"priority"`
	TimeoutSeconds *int    `json:"timeout_seconds"`
	MaxConcurrency *int    `json:"max_concurrency"`
	Enabled        *bool   `json:"enabled"`
}

func (s *Server) getChannelByID(ctx context.Context, id string) (*ChannelDTO, error) {
	if !isUUID(id) {
		return nil, pgx.ErrNoRows
	}
	return scanChannel(s.pool.QueryRow(ctx, `SELECT `+channelSelectColumns+channelFrom+` WHERE c.id = $1`, id))
}

// handleListChannels implements GET /api/admin/channels (optional supplier_id filter).
func (s *Server) handleListChannels(c *gin.Context) {
	ctx := c.Request.Context()
	supplierID := strings.TrimSpace(c.Query("supplier_id"))
	query := `SELECT ` + channelSelectColumns + channelFrom
	args := []any{}
	if supplierID != "" {
		if !isUUID(supplierID) {
			writeValidation(c, "supplier_id must be a valid UUID")
			return
		}
		query += ` WHERE c.supplier_id = $1`
		args = append(args, supplierID)
	}
	query += ` ORDER BY c.created_at DESC, c.id DESC`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		writeInternal(c, err)
		return
	}
	defer rows.Close()

	items := make([]ChannelDTO, 0)
	for rows.Next() {
		ch, err := scanChannel(rows)
		if err != nil {
			writeInternal(c, err)
			return
		}
		items = append(items, *ch)
	}
	if err := rows.Err(); err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": items})
}

// handleCreateChannel implements POST /api/admin/channels.
func (s *Server) handleCreateChannel(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in channelCreateInput
	if !bindJSON(c, &in) {
		return
	}

	supplierID := strings.TrimSpace(derefStr(in.SupplierID))
	if !isUUID(supplierID) {
		writeValidation(c, "supplier_id must be a valid UUID")
		return
	}
	var supplierOne int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM suppliers WHERE id = $1`, supplierID).Scan(&supplierOne)
	if errors.Is(err, pgx.ErrNoRows) {
		writeValidation(c, "supplier_id does not exist")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	name, err := requiredTrimmed("name", derefStr(in.Name), 200)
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
	timeoutSeconds := 120
	if in.TimeoutSeconds != nil {
		if *in.TimeoutSeconds <= 0 {
			writeValidation(c, "timeout_seconds must be greater than 0")
			return
		}
		if err := int32Range("timeout_seconds", *in.TimeoutSeconds); err != nil {
			writeValidation(c, err.Error())
			return
		}
		timeoutSeconds = *in.TimeoutSeconds
	}
	maxConcurrency := 8
	if in.MaxConcurrency != nil {
		if *in.MaxConcurrency <= 0 {
			writeValidation(c, "max_concurrency must be greater than 0")
			return
		}
		if err := int32Range("max_concurrency", *in.MaxConcurrency); err != nil {
			writeValidation(c, err.Error())
			return
		}
		maxConcurrency = *in.MaxConcurrency
	}
	enabled := derefBool(in.Enabled, true)

	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO channels (supplier_id, name, priority, timeout_seconds, max_concurrency, enabled)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		supplierID, name, priority, timeoutSeconds, maxConcurrency, enabled,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a channel with this name already exists for the supplier")
			return
		}
		writeInternal(c, err)
		return
	}

	ch, err := s.getChannelByID(ctx, id)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "channel.create", "channel", id, map[string]any{
		"supplier_id":     supplierID,
		"name":            ch.Name,
		"priority":        ch.Priority,
		"timeout_seconds": ch.TimeoutSeconds,
		"max_concurrency": ch.MaxConcurrency,
		"enabled":         ch.Enabled,
	})
	writeData(c, http.StatusCreated, ch)
}

// handleUpdateChannel implements PATCH /api/admin/channels/:id.
func (s *Server) handleUpdateChannel(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	var in channelPatchInput
	if !bindJSON(c, &in) {
		return
	}

	cur, err := s.getChannelByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "channel not found")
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
	timeoutSeconds := cur.TimeoutSeconds
	if in.TimeoutSeconds != nil {
		if *in.TimeoutSeconds <= 0 {
			writeValidation(c, "timeout_seconds must be greater than 0")
			return
		}
		if err := int32Range("timeout_seconds", *in.TimeoutSeconds); err != nil {
			writeValidation(c, err.Error())
			return
		}
		if *in.TimeoutSeconds != timeoutSeconds {
			timeoutSeconds = *in.TimeoutSeconds
			changed = append(changed, "timeout_seconds")
		}
	}
	maxConcurrency := cur.MaxConcurrency
	if in.MaxConcurrency != nil {
		if *in.MaxConcurrency <= 0 {
			writeValidation(c, "max_concurrency must be greater than 0")
			return
		}
		if err := int32Range("max_concurrency", *in.MaxConcurrency); err != nil {
			writeValidation(c, err.Error())
			return
		}
		if *in.MaxConcurrency != maxConcurrency {
			maxConcurrency = *in.MaxConcurrency
			changed = append(changed, "max_concurrency")
		}
	}
	enabled := cur.Enabled
	if in.Enabled != nil {
		if *in.Enabled != enabled {
			enabled = *in.Enabled
			changed = append(changed, "enabled")
		}
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE channels
		SET name = $2, priority = $3, timeout_seconds = $4, max_concurrency = $5, enabled = $6, updated_at = now()
		WHERE id = $1`,
		cur.ID, name, priority, timeoutSeconds, maxConcurrency, enabled)
	if err != nil {
		if isUniqueViolation(err) {
			writeConflict(c, "a channel with this name already exists for the supplier")
			return
		}
		writeInternal(c, err)
		return
	}

	ch, err := s.getChannelByID(ctx, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	s.writeAudit(ctx, actor, "channel.update", "channel", ch.ID, map[string]any{
		"supplier_id": ch.SupplierID,
		"name":        ch.Name,
		"fields":      nonNilStrings(changed),
	})
	writeData(c, http.StatusOK, ch)
}

// handleDeleteChannel implements DELETE /api/admin/channels/:id.
func (s *Server) handleDeleteChannel(c *gin.Context) {
	actor := currentAdmin(c)
	ctx := c.Request.Context()
	cur, err := s.getChannelByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "channel not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	tag, err := s.pool.Exec(ctx, `
		DELETE FROM channels c
		WHERE c.id = $1 AND NOT EXISTS (SELECT 1 FROM model_bindings b WHERE b.channel_id = c.id)`, cur.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	if tag.RowsAffected() == 0 {
		var one int
		err := s.pool.QueryRow(ctx, `SELECT 1 FROM channels WHERE id = $1`, cur.ID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			writeNotFound(c, "channel not found")
			return
		}
		if err != nil {
			writeInternal(c, err)
			return
		}
		writeError(c, http.StatusConflict, "CHANNEL_IN_USE", "channel is referenced by model bindings; remove them first")
		return
	}
	s.writeAudit(ctx, actor, "channel.delete", "channel", cur.ID, map[string]any{
		"supplier_id": cur.SupplierID,
		"name":        cur.Name,
	})
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}
