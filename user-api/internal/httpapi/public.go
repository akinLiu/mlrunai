package httpapi

import (
	"mime"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/secure"
)

func (s *Server) publicConfig(c *gin.Context) {
	cfg, err := s.Svc.GetPublicConfig(c.Request.Context())
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, cfg)
}

func (s *Server) publicModels(c *gin.Context) {
	models, err := s.Svc.Catalog(c.Request.Context(), nil)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": models})
}

// publicFileDownload serves asset bytes for signed URLs generated in asset
// content_url fields. No Authorization header is required; the HMAC signature
// binds the asset id, owning user id and expiry.
func (s *Server) publicFileDownload(c *gin.Context) {
	ctx := c.Request.Context()
	file, err := s.Svc.LookupAssetFile(ctx, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	expStr := c.Query("exp")
	sig := c.Query("sig")
	exp, perr := strconv.ParseInt(expStr, 10, 64)
	valid := perr == nil && sig != "" && exp >= s.Svc.Now().Unix() &&
		secure.VerifyAssetSignature(s.Svc.Cfg.AssetSigningSecret, file.ID, file.UserID, sig, exp)
	if !valid {
		s.writeError(c, apperr.Forbidden("FORBIDDEN", "Invalid or expired file signature"))
		return
	}
	rc, err := s.Svc.Storage.Get(ctx, file.StorageKey)
	if err != nil {
		s.Svc.Logger.Printf("http: file %s storage read failed: %v", file.ID, err)
		s.writeError(c, apperr.NotFound("File not found"))
		return
	}
	defer rc.Close()

	disposition := "inline"
	if d := mime.FormatMediaType("inline", map[string]string{"filename": file.Filename}); d != "" {
		disposition = d
	}
	headers := map[string]string{
		"Content-Disposition":    disposition,
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, max-age=3600",
	}
	c.DataFromReader(http.StatusOK, file.SizeBytes, file.ContentType, rc, headers)
}
