package httpapi

import (
	"context"
	"encoding/json"
	"log"

	"github.com/gin-gonic/gin"
)

// writeAudit inserts one admin audit log row using the authenticated actor.
// It is called only after the protected mutation succeeded. Audit persistence
// failures are logged but never fail the already-committed admin operation.
func (s *Server) writeAudit(ctx context.Context, actor *UserDTO, action, targetType, targetID string, metadata map[string]any) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	raw, err := json.Marshal(metadata)
	if err != nil {
		log.Printf("audit metadata marshal error for action %s: %v", action, err)
		raw = []byte("{}")
	}
	actorID, actorEmail := "", ""
	if actor != nil {
		actorID, actorEmail = actor.ID, actor.Email
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (actor_user_id, actor_email, action, target_type, target_id, metadata)
		VALUES (NULLIF($1::text, '')::uuid, $2, $3, $4, $5, $6::jsonb)`,
		actorID, actorEmail, action, targetType, targetID, string(raw),
	)
	if err != nil {
		log.Printf("failed to write audit log (action=%s, target=%s/%s): %v", action, targetType, targetID, err)
	}
}

// handleListAuditLogs implements GET /api/admin/audit-logs.
func (s *Server) handleListAuditLogs(c *gin.Context) {
	ctx := c.Request.Context()
	p := parsePagination(c)
	action := c.Query("action")

	where := ""
	args := []any{}
	if action != "" {
		args = append(args, action)
		where = " WHERE action = $1"
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_logs`+where, args...).Scan(&total); err != nil {
		writeInternal(c, err)
		return
	}

	limitPh := len(args) + 1
	offsetPh := len(args) + 2
	query := `SELECT id, actor_user_id, actor_email, action, target_type, target_id, metadata, created_at
		FROM audit_logs` + where +
		` ORDER BY created_at DESC, id DESC LIMIT $` + itoa(limitPh) + ` OFFSET $` + itoa(offsetPh)
	args = append(args, p.PageSize, p.Offset())

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		writeInternal(c, err)
		return
	}
	defer rows.Close()

	items := make([]AuditLogDTO, 0)
	for rows.Next() {
		var (
			a        AuditLogDTO
			metadata []byte
		)
		if err := rows.Scan(&a.ID, &a.ActorUserID, &a.ActorEmail, &a.Action, &a.TargetType, &a.TargetID, &metadata, &a.CreatedAt); err != nil {
			writeInternal(c, err)
			return
		}
		a.Metadata = rawOr(metadata, "{}")
		a.CreatedAt = utc(a.CreatedAt)
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, 200, newPage(items, total, p))
}
