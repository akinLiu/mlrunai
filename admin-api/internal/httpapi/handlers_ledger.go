package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// ledgerQuery describes filters for select-only ledger queries.
type ledgerQuery struct {
	UserID string
	Type   string
	Limit  int
	Offset int
}

func buildLedgerWhere(q ledgerQuery) (string, []any) {
	var conds []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if q.UserID != "" {
		conds = append(conds, "l.user_id = "+arg(q.UserID))
	}
	if q.Type != "" {
		conds = append(conds, "l.type = "+arg(q.Type))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// queryLedger runs a SELECT-only ledger query joining the owner's email.
func (s *Server) queryLedger(ctx context.Context, q ledgerQuery) ([]LedgerEntryDTO, error) {
	where, args := buildLedgerWhere(q)
	limit := q.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	args = append(args, limit, q.Offset)
	limitPh := fmt.Sprintf("$%d", len(args)-1)
	offsetPh := fmt.Sprintf("$%d", len(args))

	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.user_id, u.email, l.type, l.available_delta_micros, l.frozen_delta_micros,
		       l.balance_after_available, l.balance_after_frozen, l.reference_type, l.reference_id,
		       l.idempotency_key, l.note, l.created_by, l.created_at
		FROM ledger_entries l JOIN users u ON u.id = l.user_id`+where+`
		ORDER BY l.created_at DESC, l.id DESC LIMIT `+limitPh+` OFFSET `+offsetPh, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]LedgerEntryDTO, 0)
	for rows.Next() {
		var e LedgerEntryDTO
		if err := rows.Scan(
			&e.ID, &e.UserID, &e.UserEmail, &e.Type, &e.AvailableDeltaMicros, &e.FrozenDeltaMicros,
			&e.BalanceAfterAvailable, &e.BalanceAfterFrozen, &e.ReferenceType, &e.ReferenceID,
			&e.IdempotencyKey, &e.Note, &e.CreatedBy, &e.CreatedAt,
		); err != nil {
			return nil, err
		}
		e.CreatedAt = utc(e.CreatedAt)
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// handleListLedger implements GET /api/admin/ledger.
func (s *Server) handleListLedger(c *gin.Context) {
	ctx := c.Request.Context()
	p := parsePagination(c)
	q := ledgerQuery{
		UserID: strings.TrimSpace(c.Query("user_id")),
		Type:   strings.TrimSpace(c.Query("type")),
	}
	if q.UserID != "" && !isUUID(q.UserID) {
		writeValidation(c, "user_id must be a valid UUID")
		return
	}
	if q.Type != "" && !validLedgerTypes[q.Type] {
		writeValidation(c, "type must be one of grant, freeze, settle, refund, adjust")
		return
	}

	where, args := buildLedgerWhere(q)
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM ledger_entries l`+where, args...).Scan(&total); err != nil {
		writeInternal(c, err)
		return
	}
	q.Limit = p.PageSize
	q.Offset = p.Offset()
	items, err := s.queryLedger(ctx, q)
	if err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, newPage(items, total, p))
}
