package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"mlrunai/user-api/internal/apperr"
	"mlrunai/user-api/internal/service"
)

// ---- me / dashboard / models ------------------------------------------------

func (s *Server) meGet(c *gin.Context) {
	ctx := c.Request.Context()
	u := getUser(c)
	user, err := s.Svc.GetUser(ctx, u.ID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	wallet, err := s.Svc.GetWallet(ctx, u.ID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"user": user, "wallet": wallet})
}

func (s *Server) mePatch(c *gin.Context) {
	var req struct {
		Name string `json:"name"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	user, err := s.Svc.UpdateProfile(c.Request.Context(), getUser(c).ID, req.Name)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"user": user})
}

func (s *Server) dashboard(c *gin.Context) {
	d, err := s.Svc.GetDashboard(c.Request.Context(), getUser(c).ID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, d)
}

func (s *Server) webModels(c *gin.Context) {
	models, err := s.Svc.Catalog(c.Request.Context(), nil)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": models})
}

// ---- projects ----------------------------------------------------------------

func (s *Server) projectsList(c *gin.Context) {
	ctx := c.Request.Context()
	out, err := s.Svc.ListProjects(ctx, getUser(c).ID, parsePage(c), c.Query("q"), c.Query("status"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, out)
}

func (s *Server) projectsCreate(c *gin.Context) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	p, err := s.Svc.CreateProject(c.Request.Context(), getUser(c).ID, req.Name, req.Description)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusCreated, p)
}

func (s *Server) projectsGet(c *gin.Context) {
	d, err := s.Svc.GetProject(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, d)
}

func (s *Server) projectsPatch(c *gin.Context) {
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		Status      *string `json:"status"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	p, err := s.Svc.UpdateProject(c.Request.Context(), getUser(c).ID, c.Param("id"), service.UpdateProjectInput{
		Name:        req.Name,
		Description: req.Description,
		Status:      req.Status,
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, p)
}

func (s *Server) projectsDelete(c *gin.Context) {
	if err := s.Svc.DeleteProject(c.Request.Context(), getUser(c).ID, c.Param("id")); err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}

// ---- folders -----------------------------------------------------------------

func (s *Server) foldersList(c *gin.Context) {
	items, err := s.Svc.ListFolders(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": items})
}

func (s *Server) foldersCreate(c *gin.Context) {
	var req struct {
		Name string `json:"name"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	f, err := s.Svc.CreateFolder(c.Request.Context(), getUser(c).ID, c.Param("id"), req.Name)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusCreated, f)
}

func (s *Server) foldersPatch(c *gin.Context) {
	var req struct {
		Name string `json:"name"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	f, err := s.Svc.UpdateFolder(c.Request.Context(), getUser(c).ID, c.Param("id"), req.Name)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, f)
}

func (s *Server) foldersDelete(c *gin.Context) {
	if err := s.Svc.DeleteFolder(c.Request.Context(), getUser(c).ID, c.Param("id")); err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}

// ---- tags --------------------------------------------------------------------

func (s *Server) tagsList(c *gin.Context) {
	items, err := s.Svc.ListTags(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": items})
}

func (s *Server) tagsCreate(c *gin.Context) {
	var req struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	t, err := s.Svc.CreateTag(c.Request.Context(), getUser(c).ID, c.Param("id"), req.Name, req.Color)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusCreated, t)
}

func (s *Server) tagsDelete(c *gin.Context) {
	if err := s.Svc.DeleteTag(c.Request.Context(), getUser(c).ID, c.Param("id")); err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}

// ---- assets ------------------------------------------------------------------

func (s *Server) assetsList(c *gin.Context) {
	out, err := s.Svc.ListAssets(c.Request.Context(), getUser(c).ID, parsePage(c), service.AssetListFilter{
		ProjectID: c.Query("project_id"),
		FolderID:  c.Query("folder_id"),
		Kind:      c.Query("kind"),
		Source:    c.Query("source"),
		Query:     c.Query("q"),
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, out)
}

func (s *Server) assetsUploadWeb(c *gin.Context) {
	s.handleAssetUpload(c, getUser(c).ID, true)
}

// handleAssetUpload parses a multipart upload ("file" plus optional
// project_id/folder_id for web requests) and stores it.
func (s *Server) handleAssetUpload(c *gin.Context, userID string, allowPlacement bool) {
	ctx := c.Request.Context()
	settings, err := s.Svc.Settings(ctx)
	if err != nil {
		s.writeError(c, err)
		return
	}
	maxBytes := int64(settings.MaxUploadMB) << 20
	if maxBytes <= 0 {
		maxBytes = 50 << 20
	}
	const multipartOverhead = 1 << 20
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes+multipartOverhead)
	if err := c.Request.ParseMultipartForm(16 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) || strings.Contains(strings.ToLower(err.Error()), "too large") {
			s.writeError(c, apperr.FileTooLarge())
			return
		}
		s.writeError(c, apperr.Validation("Invalid multipart form: "+err.Error()))
		return
	}
	if c.Request.MultipartForm != nil {
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	}
	fh, err := c.FormFile("file")
	if err != nil {
		s.writeError(c, apperr.Validation("file is required"))
		return
	}
	if fh.Size > maxBytes {
		s.writeError(c, apperr.FileTooLarge())
		return
	}
	f, err := fh.Open()
	if err != nil {
		s.writeError(c, err)
		return
	}
	defer f.Close()

	var projectID, folderID *string
	if allowPlacement {
		if v := strings.TrimSpace(c.Request.FormValue("project_id")); v != "" {
			projectID = &v
		}
		if v := strings.TrimSpace(c.Request.FormValue("folder_id")); v != "" {
			folderID = &v
		}
	}
	asset, err := s.Svc.UploadAsset(ctx, userID, projectID, folderID, fh.Filename, fh.Size, f)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusCreated, asset)
}

func (s *Server) assetsGet(c *gin.Context) {
	a, err := s.Svc.GetAsset(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, a)
}

func (s *Server) assetsPatch(c *gin.Context) {
	var req struct {
		Filename *string         `json:"filename"`
		FolderID json.RawMessage `json:"folder_id"`
		TagIDs   json.RawMessage `json:"tag_ids"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	a, err := s.Svc.UpdateAsset(c.Request.Context(), getUser(c).ID, c.Param("id"), service.UpdateAssetInput{
		Filename: req.Filename,
		FolderID: req.FolderID,
		TagIDs:   req.TagIDs,
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, a)
}

func (s *Server) assetsDelete(c *gin.Context) {
	if err := s.Svc.DeleteAsset(c.Request.Context(), getUser(c).ID, c.Param("id")); err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"deleted": true})
}

// ---- tasks -------------------------------------------------------------------

type taskCreateRequest struct {
	ProjectID      *string        `json:"project_id"`
	ModelVersionID string         `json:"model_version_id"`
	Prompt         string         `json:"prompt"`
	Params         map[string]any `json:"params"`
	InputAssetIDs  []string       `json:"input_asset_ids"`
	IdempotencyKey *string        `json:"idempotency_key"`
}

func (s *Server) tasksList(c *gin.Context) {
	out, err := s.Svc.ListTasks(c.Request.Context(), getUser(c).ID, parsePage(c), service.TaskListFilter{
		ProjectID: c.Query("project_id"),
		Status:    c.Query("status"),
		Modality:  c.Query("modality"),
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, out)
}

func (s *Server) tasksCreateWeb(c *gin.Context) {
	var req taskCreateRequest
	if !s.bindJSON(c, &req) {
		return
	}
	ctx := c.Request.Context()
	task, created, err := s.Svc.CreateTask(ctx, service.CreateTaskInput{
		UserID:         getUser(c).ID,
		Source:         service.SourceWeb,
		ProjectID:      req.ProjectID,
		ModelVersionID: req.ModelVersionID,
		Prompt:         req.Prompt,
		Params:         req.Params,
		InputAssetIDs:  req.InputAssetIDs,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeData(c, status, task)
}

func (s *Server) tasksGet(c *gin.Context) {
	task, err := s.Svc.GetTask(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, task)
}

func (s *Server) tasksCancel(c *gin.Context) {
	task, err := s.Svc.CancelTask(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, task)
}

// ---- wallet ------------------------------------------------------------------

func (s *Server) walletGet(c *gin.Context) {
	w, err := s.Svc.GetWallet(c.Request.Context(), getUser(c).ID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, w)
}

func (s *Server) ledgerList(c *gin.Context) {
	out, err := s.Svc.ListLedger(c.Request.Context(), getUser(c).ID, parsePage(c))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, out)
}

// ---- API keys ----------------------------------------------------------------

// parseAllowedIDsRaw parses an optional allowed_model_ids JSON value. It
// returns (nil, nil) for absent/null (unrestricted), and a possibly empty
// non-nil slice for arrays.
func parseAllowedIDsRaw(raw json.RawMessage) ([]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(trimmed), &ids); err != nil {
		return nil, errors.New("allowed_model_ids must be an array of model version ids or null")
	}
	return ids, nil
}

func (s *Server) apiKeysList(c *gin.Context) {
	keys, err := s.Svc.ListAPIKeys(c.Request.Context(), getUser(c).ID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": keys})
}

func (s *Server) apiKeysCreate(c *gin.Context) {
	var req struct {
		Name             string          `json:"name"`
		AllowedModelIDs  json.RawMessage `json:"allowed_model_ids"`
		SpendLimitMicros *int64          `json:"spend_limit_micros"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	allowed, err := parseAllowedIDsRaw(req.AllowedModelIDs)
	if err != nil {
		s.writeError(c, apperr.Validation(err.Error()))
		return
	}
	key, secret, err := s.Svc.CreateAPIKey(c.Request.Context(), getUser(c).ID, service.CreateAPIKeyInput{
		Name:             req.Name,
		AllowedModelIDs:  allowed,
		SpendLimitMicros: req.SpendLimitMicros,
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusCreated, gin.H{"api_key": key, "secret": secret})
}

func (s *Server) apiKeysPatch(c *gin.Context) {
	var req struct {
		Name             *string         `json:"name"`
		AllowedModelIDs  json.RawMessage `json:"allowed_model_ids"`
		SpendLimitMicros json.RawMessage `json:"spend_limit_micros"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	key, err := s.Svc.UpdateAPIKey(c.Request.Context(), getUser(c).ID, c.Param("id"), service.UpdateAPIKeyInput{
		Name:             req.Name,
		AllowedModelIDs:  req.AllowedModelIDs,
		SpendLimitMicros: req.SpendLimitMicros,
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"api_key": key})
}

func (s *Server) apiKeysDelete(c *gin.Context) {
	key, err := s.Svc.RevokeAPIKey(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"api_key": key})
}
