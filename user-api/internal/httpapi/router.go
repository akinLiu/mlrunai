// Package httpapi exposes the user-api HTTP routes built on gin.
package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mlrunai/user-api/internal/ratelimit"
	"mlrunai/user-api/internal/service"
)

// Server wires the service layer into HTTP handlers.
type Server struct {
	Svc           *service.Service
	AuthLimiter   *ratelimit.Limiter
	APIKeyLimiter *ratelimit.Limiter
}

// New constructs a Server around a Service.
func New(svc *service.Service) *Server {
	return &Server{Svc: svc}
}

// Router builds the gin engine with every route registered. Rate limiters are
// created from the current configuration on each call.
func (s *Server) Router() *gin.Engine {
	s.AuthLimiter = s.newAuthLimiter()
	s.APIKeyLimiter = s.newAPIKeyLimiter()

	r := gin.New()
	r.Use(gin.Recovery(), s.corsMiddleware())

	r.GET("/health", s.health)
	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"code": "NOT_FOUND", "message": "Route not found"}})
	})

	// Public + auth.
	api := r.Group("/api")
	api.GET("/public/config", s.publicConfig)
	api.GET("/public/models", s.publicModels)
	api.GET("/files/:id", s.publicFileDownload)

	auth := api.Group("/auth", s.authRateLimitMiddleware())
	auth.POST("/register", s.register)
	auth.POST("/verify-email", s.verifyEmail)
	auth.POST("/resend-verification", s.resendVerification)
	auth.POST("/login", s.login)
	auth.POST("/forgot-password", s.forgotPassword)
	auth.POST("/reset-password", s.resetPassword)

	// Website (JWT).
	web := api.Group("/web", s.jwtMiddleware())
	web.GET("/me", s.meGet)
	web.PATCH("/me", s.mePatch)
	web.GET("/dashboard", s.dashboard)
	web.GET("/models", s.webModels)

	web.GET("/projects", s.projectsList)
	web.POST("/projects", s.projectsCreate)
	web.GET("/projects/:id", s.projectsGet)
	web.PATCH("/projects/:id", s.projectsPatch)
	web.DELETE("/projects/:id", s.projectsDelete)
	web.GET("/projects/:id/folders", s.foldersList)
	web.POST("/projects/:id/folders", s.foldersCreate)
	web.PATCH("/folders/:id", s.foldersPatch)
	web.DELETE("/folders/:id", s.foldersDelete)
	web.GET("/projects/:id/tags", s.tagsList)
	web.POST("/projects/:id/tags", s.tagsCreate)
	web.DELETE("/tags/:id", s.tagsDelete)

	web.GET("/assets", s.assetsList)
	web.POST("/assets", s.assetsUploadWeb)
	web.GET("/assets/:id", s.assetsGet)
	web.PATCH("/assets/:id", s.assetsPatch)
	web.DELETE("/assets/:id", s.assetsDelete)

	web.GET("/tasks", s.tasksList)
	web.POST("/tasks", s.tasksCreateWeb)
	web.GET("/tasks/:id", s.tasksGet)
	web.POST("/tasks/:id/cancel", s.tasksCancel)

	web.GET("/wallet", s.walletGet)
	web.GET("/wallet/ledger", s.ledgerList)

	web.GET("/api-keys", s.apiKeysList)
	web.POST("/api-keys", s.apiKeysCreate)
	web.PATCH("/api-keys/:id", s.apiKeysPatch)
	web.DELETE("/api-keys/:id", s.apiKeysDelete)

	// Open API (API key).
	open := r.Group("/open/v1", s.apiKeyMiddleware(), s.apiKeyRateLimitMiddleware())
	open.GET("/models", s.openModels)
	open.POST("/assets", s.openAssetsUpload)
	open.POST("/tasks", s.openTasksCreate)
	open.GET("/tasks", s.openTasksList)
	open.GET("/tasks/:id", s.openTasksGet)
	open.POST("/tasks/:id/cancel", s.openTasksCancel)
	open.GET("/wallet", s.openWallet)
	open.GET("/usage", s.openUsage)

	// Internal (admin-api).
	internal := r.Group("/internal", s.internalMiddleware())
	internal.POST("/users/:id/status", s.internalUserStatus)
	internal.POST("/users/:id/role", s.internalUserRole)
	internal.POST("/users/:id/credits", s.internalUserCredits)
	internal.POST("/tasks/:id/resolve", s.internalTaskResolve)

	return r
}

// health is a plain liveness probe (not wrapped in the data envelope).
func (s *Server) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
