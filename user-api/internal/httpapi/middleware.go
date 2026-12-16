package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/ratelimit"
	"mlrunai/user-api/internal/service"
)

const (
	ctxUserKey   = "auth.user"
	ctxAPIKeyKey = "auth.api_key"
)

func getUser(c *gin.Context) service.User {
	v, ok := c.Get(ctxUserKey)
	if !ok {
		return service.User{}
	}
	u, _ := v.(service.User)
	return u
}

func getAPIKey(c *gin.Context) service.APIKey {
	v, ok := c.Get(ctxAPIKeyKey)
	if !ok {
		return service.APIKey{}
	}
	k, _ := v.(service.APIKey)
	return k
}

// corsMiddleware allows the configured FRONTEND_BASE_URL origin for browser
// requests and answers CORS preflight requests.
func (s *Server) corsMiddleware() gin.HandlerFunc {
	allowed := strings.TrimRight(s.Svc.Cfg.FrontendBaseURL, "/")
	return func(c *gin.Context) {
		origin := strings.TrimRight(c.GetHeader("Origin"), "/")
		if origin != "" && allowed != "" && origin == allowed {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Internal-Token")
			c.Header("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// authRateLimitMiddleware limits unauthenticated auth endpoints per client IP.
func (s *Server) authRateLimitMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter := s.AuthLimiter; limiter != nil && !limiter.Allow("ip:"+c.ClientIP()) {
			s.writeError(c, apperr.TooManyRequests("Too many authentication requests, please try again later"))
			return
		}
		c.Next()
	}
}

// jwtMiddleware authenticates website requests using a user JWT. The user is
// loaded from the database on every request so disabled accounts are rejected
// immediately.
func (s *Server) jwtMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authz := strings.TrimSpace(c.GetHeader("Authorization"))
		token := ""
		if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
			token = strings.TrimSpace(authz[7:])
		}
		if token == "" {
			s.writeError(c, apperr.Unauthorized("Authentication required"))
			return
		}
		claims, err := s.Svc.JWT.Parse(token)
		if err != nil {
			s.writeError(c, apperr.Unauthorized("Invalid or expired token"))
			return
		}
		if _, err := uuid.Parse(claims.Subject); err != nil {
			s.writeError(c, apperr.Unauthorized("Invalid or expired token"))
			return
		}
		user, err := s.Svc.GetUser(c.Request.Context(), claims.Subject)
		if err != nil {
			if _, ok := apperr.As(err); ok {
				s.writeError(c, apperr.Unauthorized("Invalid or expired token"))
				return
			}
			s.writeError(c, err)
			return
		}
		if user.Status != "active" {
			s.writeError(c, apperr.AccountDisabled())
			return
		}
		c.Set(ctxUserKey, user)
		c.Next()
	}
}

// apiKeyMiddleware authenticates open API requests using a Bearer sk_live_...
// key and loads the owning user.
func (s *Server) apiKeyMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authz := strings.TrimSpace(c.GetHeader("Authorization"))
		token := ""
		if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
			token = strings.TrimSpace(authz[7:])
		}
		if token == "" {
			s.writeError(c, apperr.InvalidAPIKey())
			return
		}
		key, user, err := s.Svc.AuthenticateAPIKey(c.Request.Context(), token)
		if err != nil {
			if _, ok := apperr.As(err); ok {
				s.writeError(c, err)
				return
			}
			s.writeError(c, err)
			return
		}
		if user.Status != "active" {
			s.writeError(c, apperr.InvalidAPIKey())
			return
		}
		c.Set(ctxAPIKeyKey, key)
		c.Set(ctxUserKey, user)
		c.Next()
	}
}

// apiKeyRateLimitMiddleware limits requests per API key id.
func (s *Server) apiKeyRateLimitMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := getAPIKey(c)
		if limiter := s.APIKeyLimiter; limiter != nil && !limiter.Allow("apikey:"+key.ID) {
			s.writeError(c, apperr.RateLimited())
			return
		}
		c.Next()
	}
}

// internalMiddleware authenticates admin-api internal calls via
// X-Internal-Token using a constant-time comparison.
func (s *Server) internalMiddleware() gin.HandlerFunc {
	expected := s.Svc.Cfg.InternalAPIToken
	return func(c *gin.Context) {
		provided := c.GetHeader("X-Internal-Token")
		if provided == "" || expected == "" ||
			subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			s.writeError(c, apperr.Unauthorized("Invalid internal token"))
			return
		}
		c.Next()
	}
}

// newAuthLimiter builds the per-IP auth limiter from configuration.
func (s *Server) newAuthLimiter() *ratelimit.Limiter {
	return ratelimit.New(s.Svc.Cfg.AuthRateLimitPerMinute)
}

// newAPIKeyLimiter builds the per-key open API limiter from configuration.
func (s *Server) newAPIKeyLimiter() *ratelimit.Limiter {
	return ratelimit.New(s.Svc.Cfg.APIKeyRateLimitPerMinute)
}
