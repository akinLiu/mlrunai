package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"mlrunai/admin-api/internal/auth"
)

type loginInput struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

type loginResponse struct {
	Token string   `json:"token"`
	User  *UserDTO `json:"user"`
}

// handleLogin implements POST /api/admin/auth/login.
//
// Credentials are verified against the shared users table. The account must be
// active and have role admin or super_admin; email verification is not required
// for admin console accounts.
func (s *Server) handleLogin(c *gin.Context) {
	var in loginInput
	if !bindJSON(c, &in) {
		return
	}
	email := strings.TrimSpace(derefStr(in.Email))
	password := derefStr(in.Password)
	if email == "" || password == "" {
		writeValidation(c, "email and password are required")
		return
	}

	var (
		id           string
		dbEmail      string
		passwordHash string
		name         string
		role         string
		status       string
		verifiedAt   *time.Time
		createdAt    time.Time
	)
	err := s.pool.QueryRow(c.Request.Context(), `
		SELECT id, email, password_hash, name, role, status, email_verified_at, created_at
		FROM users WHERE lower(email) = lower($1)`, email,
	).Scan(&id, &dbEmail, &passwordHash, &name, &role, &status, &verifiedAt, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid email or password")
		return
	}
	if err != nil {
		writeInternal(c, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		writeError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid email or password")
		return
	}
	if status != "active" {
		writeError(c, http.StatusForbidden, "ACCOUNT_DISABLED", "account is disabled")
		return
	}
	if !auth.IsAdminRole(role) {
		writeError(c, http.StatusForbidden, "NOT_ADMIN", "account does not have admin access")
		return
	}

	now := time.Now()
	token, err := auth.IssueAdminToken(s.cfg.AdminJWTSecret, id, dbEmail, role, now, auth.TokenTTL)
	if err != nil {
		writeInternal(c, err)
		return
	}
	user := &UserDTO{
		ID:              id,
		Email:           dbEmail,
		Name:            name,
		Role:            role,
		Status:          status,
		EmailVerifiedAt: utcPtr(verifiedAt),
		CreatedAt:       utc(createdAt),
	}
	writeData(c, http.StatusOK, loginResponse{Token: token, User: user})
}

// handleMe implements GET /api/admin/me.
func (s *Server) handleMe(c *gin.Context) {
	actor := currentAdmin(c)
	if actor == nil {
		writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	writeData(c, http.StatusOK, actor)
}
