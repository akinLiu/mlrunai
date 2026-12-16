package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/service"
)

// writeData writes the success envelope {"data": ...}.
func writeData(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"data": data})
}

// writeError writes the error envelope {"error":{"code","message"}}. Unknown
// errors are logged and reported as a generic 500.
func (s *Server) writeError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if ae, ok := apperr.As(err); ok {
		c.AbortWithStatusJSON(ae.Status, gin.H{
			"error": gin.H{
				"code":    ae.Code,
				"message": ae.Message,
			},
		})
		return
	}
	if s.Svc != nil && s.Svc.Logger != nil {
		s.Svc.Logger.Printf("http: %s %s: unexpected error: %v", c.Request.Method, c.FullPath(), err)
	}
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
		"error": gin.H{
			"code":    "INTERNAL_ERROR",
			"message": "Internal server error",
		},
	})
}

// bindJSON decodes a JSON request body into dst, writing a VALIDATION_ERROR on
// failure.
func (s *Server) bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		s.writeError(c, apperr.Validation("Invalid request body: "+err.Error()))
		return false
	}
	return true
}

// parsePage parses ?page= and ?page_size= with defaults 1 and 20, max 100.
func parsePage(c *gin.Context) service.Page {
	page, err := strconv.Atoi(c.Query("page"))
	if err != nil || page < 1 {
		page = 1
	}
	size, err := strconv.Atoi(c.Query("page_size"))
	if err != nil || size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return service.Page{Page: page, PageSize: size}
}
