package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mlrunai/user-api/internal/service"
)

func (s *Server) internalUserStatus(c *gin.Context) {
	var req struct {
		Status string `json:"status"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	user, err := s.Svc.UpdateUserStatus(c.Request.Context(), c.Param("id"), req.Status)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"user": user})
}

func (s *Server) internalUserRole(c *gin.Context) {
	var req struct {
		Role string `json:"role"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	user, err := s.Svc.UpdateUserRole(c.Request.Context(), c.Param("id"), req.Role)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"user": user})
}

func (s *Server) internalUserCredits(c *gin.Context) {
	var req struct {
		AmountMicros   int64  `json:"amount_micros"`
		Kind           string `json:"kind"`
		Note           string `json:"note"`
		IdempotencyKey string `json:"idempotency_key"`
		ActorID        string `json:"actor_id"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	wallet, entry, replayed, err := s.Svc.ApplyCredits(c.Request.Context(), c.Param("id"), service.CreditsRequest{
		AmountMicros:   req.AmountMicros,
		Kind:           req.Kind,
		Note:           req.Note,
		IdempotencyKey: req.IdempotencyKey,
		ActorID:        req.ActorID,
	})
	if err != nil {
		s.writeError(c, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeData(c, status, gin.H{"wallet": wallet, "entry": entry})
}

func (s *Server) internalTaskResolve(c *gin.Context) {
	var req struct {
		Action  string  `json:"action"`
		Note    string  `json:"note"`
		ActorID *string `json:"actor_id"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	task, err := s.Svc.ResolveTask(c.Request.Context(), c.Param("id"), req.Action, req.Note, req.ActorID)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, task)
}
