// Package httpapi implements the admin-api HTTP handlers, middleware and routing.
package httpapi

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"mlrunai/admin-api/internal/config"
	"mlrunai/admin-api/internal/internalclient"
)

// Server bundles dependencies shared by all handlers.
type Server struct {
	cfg      *config.Config
	pool     *pgxpool.Pool
	internal *internalclient.Client
}

// NewServer creates a Server. internal must point at the user-api internal API.
func NewServer(cfg *config.Config, pool *pgxpool.Pool, internal *internalclient.Client) *Server {
	return &Server{cfg: cfg, pool: pool, internal: internal}
}

// Router builds the Gin engine with every admin-api route registered.
func (s *Server) Router() http.Handler {
	switch s.cfg.AppEnv {
	case "test":
		gin.SetMode(gin.TestMode)
	case "development":
		gin.SetMode(gin.DebugMode)
	default:
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery())
	if s.cfg.AppEnv != "test" {
		r.Use(gin.Logger())
	}
	r.Use(s.corsMiddleware())
	r.HandleMethodNotAllowed = true
	r.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "NOT_FOUND", "route not found")
	})
	r.NoMethod(func(c *gin.Context) {
		writeError(c, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	})

	r.GET("/health", s.handleHealth)

	api := r.Group("/api/admin")
	api.POST("/auth/login", s.handleLogin)

	auth := api.Group("")
	auth.Use(s.requireAdmin())
	{
		auth.GET("/me", s.handleMe)
		auth.GET("/dashboard", s.handleDashboard)

		auth.GET("/users", s.handleListUsers)
		auth.GET("/users/:id", s.handleGetUser)
		auth.PATCH("/users/:id/status", s.handleUpdateUserStatus)
		auth.PATCH("/users/:id/role", s.handleUpdateUserRole)
		auth.POST("/users/:id/credits", s.handleAddUserCredits)

		auth.GET("/suppliers", s.handleListSuppliers)
		auth.POST("/suppliers", s.handleCreateSupplier)
		auth.PATCH("/suppliers/:id", s.handleUpdateSupplier)
		auth.DELETE("/suppliers/:id", s.handleDeleteSupplier)

		auth.GET("/channels", s.handleListChannels)
		auth.POST("/channels", s.handleCreateChannel)
		auth.PATCH("/channels/:id", s.handleUpdateChannel)
		auth.DELETE("/channels/:id", s.handleDeleteChannel)

		auth.GET("/models", s.handleListModels)
		auth.POST("/models", s.handleCreateModel)
		auth.PATCH("/models/:id", s.handleUpdateModel)
		auth.POST("/models/:id/versions", s.handleCreateVersion)
		auth.PATCH("/versions/:id", s.handleUpdateVersion)
		auth.PUT("/versions/:id/price-rules", s.handlePutPriceRules)
		auth.POST("/versions/:id/bindings", s.handleCreateBinding)
		auth.PATCH("/bindings/:id", s.handleUpdateBinding)
		auth.DELETE("/bindings/:id", s.handleDeleteBinding)

		auth.GET("/tasks", s.handleListTasks)
		auth.GET("/tasks/:id", s.handleGetTask)
		auth.POST("/tasks/:id/resolve", s.handleResolveTask)

		auth.GET("/ledger", s.handleListLedger)
		auth.GET("/audit-logs", s.handleListAuditLogs)

		auth.GET("/settings", s.handleGetSettings)
		auth.PATCH("/settings", s.handlePatchSettings)
	}

	return r
}

func (s *Server) handleHealth(c *gin.Context) {
	writeData(c, http.StatusOK, gin.H{"status": "ok"})
}

// callInternal inspects the user-api internal API response. On success it
// returns the raw "data" payload. On failure it writes the appropriate error
// response to c (forwarding user-api error envelopes verbatim, or synthesizing
// 502 UPSTREAM_UNAVAILABLE / UPSTREAM_ERROR) and returns ok=false.
func (s *Server) callInternal(c *gin.Context, resp *internalclient.Response, err error) (data []byte, ok bool) {
	if err != nil {
		log.Printf("internal api request failed: %v", err)
		writeError(c, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE", "user-api is unavailable")
		return nil, false
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if uerr := json.Unmarshal(resp.Body, &env); uerr != nil || len(bytes.TrimSpace(env.Data)) == 0 {
			log.Printf("internal api returned an invalid success body (status %d)", resp.StatusCode)
			writeError(c, http.StatusBadGateway, "UPSTREAM_ERROR", "user-api returned an invalid response")
			return nil, false
		}
		return env.Data, true
	}
	if isErrorEnvelope(resp.Body) {
		body := bytes.TrimSpace(resp.Body)
		c.Abort()
		c.Data(resp.StatusCode, "application/json; charset=utf-8", body)
		return nil, false
	}
	log.Printf("internal api returned unexpected status %d without an error envelope", resp.StatusCode)
	writeError(c, http.StatusBadGateway, "UPSTREAM_ERROR", "user-api returned an unexpected response")
	return nil, false
}

// isErrorEnvelope reports whether body is a valid {"error":{"code","message"}} envelope.
func isErrorEnvelope(body []byte) bool {
	var env struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return false
	}
	return env.Error != nil && env.Error.Code != ""
}
