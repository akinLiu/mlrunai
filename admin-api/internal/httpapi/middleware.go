package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"mlrunai/admin-api/internal/auth"
)

const contextUserKey = "admin_user"

// corsMiddleware allows requests from the configured admin-web origin and
// answers preflight OPTIONS requests.
func (s *Server) corsMiddleware() gin.HandlerFunc {
	allowedOrigin := s.cfg.FrontendBaseURL
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" && allowedOrigin != "" && origin == allowedOrigin {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept")
			h.Set("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// requireAdmin validates the admin bearer token and reloads the user from the
// database on every request, requiring an active account with an admin role.
func (s *Server) requireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if header == "" {
			writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing authorization header")
			return
		}
		parts := strings.Fields(header)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid authorization header")
			return
		}
		claims, err := auth.ParseAdminToken(s.cfg.AdminJWTSecret, parts[1], time.Now())
		if err != nil {
			writeError(c, http.StatusUnauthorized, "INVALID_TOKEN", "invalid or expired token")
			return
		}
		user, err := s.getUserByID(c.Request.Context(), claims.Subject)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(c, http.StatusUnauthorized, "INVALID_TOKEN", "invalid or expired token")
			return
		}
		if err != nil {
			writeInternal(c, err)
			return
		}
		if user.Status != "active" {
			writeError(c, http.StatusUnauthorized, "ACCOUNT_DISABLED", "account is disabled")
			return
		}
		if !auth.IsAdminRole(user.Role) {
			writeError(c, http.StatusUnauthorized, "INVALID_TOKEN", "account is not an admin")
			return
		}
		c.Set(contextUserKey, user)
		c.Next()
	}
}

// currentAdmin returns the authenticated admin for the current request.
func currentAdmin(c *gin.Context) *UserDTO {
	v, ok := c.Get(contextUserKey)
	if !ok {
		return nil
	}
	u, _ := v.(*UserDTO)
	return u
}
