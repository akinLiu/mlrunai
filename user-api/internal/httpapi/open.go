package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"mlrunai/user-api/internal/service"
)

func (s *Server) openModels(c *gin.Context) {
	key := getAPIKey(c)
	models, err := s.Svc.Catalog(c.Request.Context(), key.AllowedSet())
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"items": models})
}

func (s *Server) openAssetsUpload(c *gin.Context) {
	// Open API uploads ignore project_id/folder_id fields; the asset belongs
	// only to the key's owning user.
	s.handleAssetUpload(c, getUser(c).ID, false)
}

func (s *Server) openTasksCreate(c *gin.Context) {
	var req taskCreateRequest
	if !s.bindJSON(c, &req) {
		return
	}
	key := getAPIKey(c)
	idem := req.IdempotencyKey
	if h := strings.TrimSpace(c.GetHeader("Idempotency-Key")); h != "" {
		idem = &h
	}
	keyCopy := key
	task, created, err := s.Svc.CreateTask(c.Request.Context(), service.CreateTaskInput{
		UserID:         getUser(c).ID,
		Source:         service.SourceAPI,
		APIKey:         &keyCopy,
		ProjectID:      req.ProjectID,
		ModelVersionID: req.ModelVersionID,
		Prompt:         req.Prompt,
		Params:         req.Params,
		InputAssetIDs:  req.InputAssetIDs,
		IdempotencyKey: idem,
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

func (s *Server) openTasksList(c *gin.Context) {
	out, err := s.Svc.ListTasks(c.Request.Context(), getUser(c).ID, parsePage(c), service.TaskListFilter{
		Status: c.Query("status"),
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, out)
}

func (s *Server) openTasksGet(c *gin.Context) {
	task, err := s.Svc.GetTask(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, task)
}

func (s *Server) openTasksCancel(c *gin.Context) {
	task, err := s.Svc.CancelTask(c.Request.Context(), getUser(c).ID, c.Param("id"))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, task)
}

func (s *Server) openWallet(c *gin.Context) {
	w, err := s.Svc.GetWallet(c.Request.Context(), getUser(c).ID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, w)
}

func (s *Server) openUsage(c *gin.Context) {
	out, err := s.Svc.ListLedger(c.Request.Context(), getUser(c).ID, parsePage(c))
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, out)
}
