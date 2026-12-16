package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"mlrunai/admin-api/internal/auth"
)

// getUserByID loads a user by id. An invalid UUID yields pgx.ErrNoRows.
func (s *Server) getUserByID(ctx context.Context, id string) (*UserDTO, error) {
	if !isUUID(id) {
		return nil, pgx.ErrNoRows
	}
	return scanUser(s.pool.QueryRow(ctx, `
		SELECT id, email, name, role, status, email_verified_at, created_at
		FROM users WHERE id = $1`, id))
}

// getWallet returns the wallet for a user, or zero balances when none exists.
func (s *Server) getWallet(ctx context.Context, userID string) (*WalletDTO, error) {
	w := &WalletDTO{Currency: "USD"}
	err := s.pool.QueryRow(ctx, `SELECT available_micros, frozen_micros FROM wallets WHERE user_id = $1`, userID).
		Scan(&w.AvailableMicros, &w.FrozenMicros)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, nil
	}
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (s *Server) queryAPIKeys(ctx context.Context, userID string) ([]APIKeyDTO, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, prefix, status, allowed_model_ids, spend_limit_micros, last_used_at, created_at, revoked_at
		FROM api_keys WHERE user_id = $1 ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]APIKeyDTO, 0)
	for rows.Next() {
		var (
			k       APIKeyDTO
			allowed []byte
		)
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.Status, &allowed, &k.SpendLimitMicros, &k.LastUsedAt, &k.CreatedAt, &k.RevokedAt); err != nil {
			return nil, err
		}
		k.AllowedModelIDs = rawOrNull(allowed)
		k.LastUsedAt = utcPtr(k.LastUsedAt)
		k.CreatedAt = utc(k.CreatedAt)
		k.RevokedAt = utcPtr(k.RevokedAt)
		items = append(items, k)
	}
	return items, rows.Err()
}

// handleListUsers implements GET /api/admin/users.
func (s *Server) handleListUsers(c *gin.Context) {
	ctx := c.Request.Context()
	p := parsePagination(c)
	q := strings.TrimSpace(c.Query("q"))
	status := strings.TrimSpace(c.Query("status"))
	role := strings.TrimSpace(c.Query("role"))

	if status != "" && !validUserStatuses[status] {
		writeValidation(c, "status must be one of active, disabled")
		return
	}
	if role != "" && !validUserRoles[role] {
		writeValidation(c, "role must be one of user, admin, super_admin")
		return
	}

	var conds []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if q != "" {
		pat := "%" + escapeLike(q) + "%"
		ph := arg(pat)
		conds = append(conds, fmt.Sprintf("(u.email ILIKE %s ESCAPE '\\' OR u.name ILIKE %s ESCAPE '\\')", ph, ph))
	}
	if status != "" {
		conds = append(conds, "u.status = "+arg(status))
	}
	if role != "" {
		conds = append(conds, "u.role = "+arg(role))
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users u`+where, args...).Scan(&total); err != nil {
		writeInternal(c, err)
		return
	}

	limitPh := arg(p.PageSize)
	offsetPh := arg(p.Offset())
	query := `
		SELECT u.id, u.email, u.name, u.role, u.status, u.email_verified_at, u.created_at,
		       COALESCE(w.available_micros, 0), COALESCE(w.frozen_micros, 0),
		       (SELECT COUNT(*) FROM tasks t WHERE t.user_id = u.id)
		FROM users u LEFT JOIN wallets w ON w.user_id = u.id` + where +
		` ORDER BY u.created_at DESC, u.id DESC LIMIT ` + limitPh + ` OFFSET ` + offsetPh

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		writeInternal(c, err)
		return
	}
	defer rows.Close()

	items := make([]UserListItemDTO, 0)
	for rows.Next() {
		var u UserListItemDTO
		if err := rows.Scan(
			&u.ID, &u.Email, &u.Name, &u.Role, &u.Status, &u.EmailVerifiedAt, &u.CreatedAt,
			&u.AvailableMicros, &u.FrozenMicros, &u.TasksCount,
		); err != nil {
			writeInternal(c, err)
			return
		}
		u.EmailVerifiedAt = utcPtr(u.EmailVerifiedAt)
		u.CreatedAt = utc(u.CreatedAt)
		items = append(items, u)
	}
	if err := rows.Err(); err != nil {
		writeInternal(c, err)
		return
	}
	writeData(c, http.StatusOK, newPage(items, total, p))
}

// handleGetUser implements GET /api/admin/users/:id.
func (s *Server) handleGetUser(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")
	user, err := s.getUserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "user not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	wallet, err := s.getWallet(ctx, user.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}
	recentTasks, err := s.queryTasks(ctx, taskQuery{UserID: user.ID, Limit: 10})
	if err != nil {
		writeInternal(c, err)
		return
	}
	ledger, err := s.queryLedger(ctx, ledgerQuery{UserID: user.ID, Limit: 20})
	if err != nil {
		writeInternal(c, err)
		return
	}
	apiKeys, err := s.queryAPIKeys(ctx, user.ID)
	if err != nil {
		writeInternal(c, err)
		return
	}

	writeData(c, http.StatusOK, gin.H{
		"user":         user,
		"wallet":       wallet,
		"recent_tasks": recentTasks,
		"ledger":       ledger,
		"api_keys":     apiKeys,
	})
}

type statusInput struct {
	Status *string `json:"status"`
}

// handleUpdateUserStatus implements PATCH /api/admin/users/:id/status.
func (s *Server) handleUpdateUserStatus(c *gin.Context) {
	actor := currentAdmin(c)
	if actor == nil {
		writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	var in statusInput
	if !bindJSON(c, &in) {
		return
	}
	status := strings.TrimSpace(derefStr(in.Status))
	if !validUserStatuses[status] {
		writeValidation(c, "status must be one of active, disabled")
		return
	}

	ctx := c.Request.Context()
	target, err := s.getUserByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "user not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	// Guards evaluated before calling user-api.
	if target.ID == actor.ID {
		writeError(c, http.StatusForbidden, "FORBIDDEN_TARGET", "you cannot change your own account status")
		return
	}
	if target.Role == auth.RoleSuperAdmin && actor.Role != auth.RoleSuperAdmin {
		writeError(c, http.StatusForbidden, "FORBIDDEN_TARGET", "only a super_admin can modify a super_admin account")
		return
	}

	resp, err := s.internal.PostJSON(ctx, "/internal/users/"+url.PathEscape(target.ID)+"/status", map[string]string{"status": status})
	data, ok := s.callInternal(c, resp, err)
	if !ok {
		return
	}
	s.writeAudit(ctx, actor, "user.status", "user", target.ID, map[string]any{
		"email": target.Email,
		"from":  target.Status,
		"to":    status,
	})
	writeRawData(c, http.StatusOK, data)
}

type roleInput struct {
	Role *string `json:"role"`
}

// handleUpdateUserRole implements PATCH /api/admin/users/:id/role (super_admin only).
func (s *Server) handleUpdateUserRole(c *gin.Context) {
	actor := currentAdmin(c)
	if actor == nil {
		writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	if actor.Role != auth.RoleSuperAdmin {
		writeError(c, http.StatusForbidden, "FORBIDDEN", "only a super_admin can change user roles")
		return
	}
	var in roleInput
	if !bindJSON(c, &in) {
		return
	}
	role := strings.TrimSpace(derefStr(in.Role))
	if !validUserRoles[role] {
		writeValidation(c, "role must be one of user, admin, super_admin")
		return
	}

	ctx := c.Request.Context()
	target, err := s.getUserByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "user not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}
	if target.ID == actor.ID {
		writeError(c, http.StatusBadRequest, "CANNOT_MODIFY_SELF", "you cannot change your own role")
		return
	}

	resp, err := s.internal.PostJSON(ctx, "/internal/users/"+url.PathEscape(target.ID)+"/role", map[string]string{"role": role})
	data, ok := s.callInternal(c, resp, err)
	if !ok {
		return
	}
	s.writeAudit(ctx, actor, "user.role", "user", target.ID, map[string]any{
		"email": target.Email,
		"from":  target.Role,
		"to":    role,
	})
	writeRawData(c, http.StatusOK, data)
}

type creditsInput struct {
	AmountMicros   *int64  `json:"amount_micros"`
	Kind           *string `json:"kind"`
	Note           *string `json:"note"`
	IdempotencyKey *string `json:"idempotency_key"`
}

// handleAddUserCredits implements POST /api/admin/users/:id/credits.
func (s *Server) handleAddUserCredits(c *gin.Context) {
	actor := currentAdmin(c)
	if actor == nil {
		writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	var in creditsInput
	if !bindJSON(c, &in) {
		return
	}
	if in.AmountMicros == nil {
		writeValidation(c, "amount_micros is required")
		return
	}
	amount := *in.AmountMicros
	if amount == 0 {
		writeValidation(c, "amount_micros must be non-zero")
		return
	}
	kind := strings.TrimSpace(derefStr(in.Kind))
	if kind != "grant" && kind != "adjust" {
		writeValidation(c, "kind must be one of grant, adjust")
		return
	}
	if kind == "grant" && amount <= 0 {
		writeValidation(c, "grant amount_micros must be positive")
		return
	}
	note := strings.TrimSpace(derefStr(in.Note))
	if kind == "adjust" && note == "" {
		writeValidation(c, "note is required for adjust")
		return
	}
	if runeLen(note) > 1000 {
		writeValidation(c, "note must be at most 1000 characters")
		return
	}
	idem := strings.TrimSpace(derefStr(in.IdempotencyKey))
	if idem == "" {
		writeValidation(c, "idempotency_key is required")
		return
	}
	if runeLen(idem) > 200 {
		writeValidation(c, "idempotency_key must be at most 200 characters")
		return
	}

	ctx := c.Request.Context()
	target, err := s.getUserByID(ctx, c.Param("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeNotFound(c, "user not found")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}

	payload := map[string]any{
		"amount_micros":   amount,
		"kind":            kind,
		"note":            note,
		"idempotency_key": idem,
		"actor_id":        actor.ID,
	}
	resp, err := s.internal.PostJSON(ctx, "/internal/users/"+url.PathEscape(target.ID)+"/credits", payload)
	data, ok := s.callInternal(c, resp, err)
	if !ok {
		return
	}
	s.writeAudit(ctx, actor, "user.credits", "user", target.ID, map[string]any{
		"email":           target.Email,
		"amount_micros":   amount,
		"kind":            kind,
		"note":            note,
		"idempotency_key": idem,
	})
	writeRawData(c, http.StatusOK, data)
}
