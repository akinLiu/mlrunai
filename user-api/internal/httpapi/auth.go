package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) register(c *gin.Context) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	user, devCode, err := s.Svc.Register(c.Request.Context(), req.Email, req.Password, req.Name)
	if err != nil {
		s.writeError(c, err)
		return
	}
	resp := gin.H{"user": user, "verification_required": true}
	if devCode != nil {
		resp["dev_verification_code"] = *devCode
	}
	writeData(c, http.StatusCreated, resp)
}

func (s *Server) verifyEmail(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	if err := s.Svc.VerifyEmail(c.Request.Context(), req.Email, req.Code); err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"verified": true})
}

func (s *Server) resendVerification(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	devCode, err := s.Svc.ResendVerification(c.Request.Context(), req.Email)
	if err != nil {
		s.writeError(c, err)
		return
	}
	resp := gin.H{"sent": true}
	if devCode != nil {
		resp["dev_verification_code"] = *devCode
	}
	writeData(c, http.StatusOK, resp)
}

func (s *Server) login(c *gin.Context) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	token, user, err := s.Svc.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"token": token, "user": user})
}

func (s *Server) forgotPassword(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	devCode, err := s.Svc.ForgotPassword(c.Request.Context(), req.Email)
	if err != nil {
		s.writeError(c, err)
		return
	}
	resp := gin.H{"sent": true}
	if devCode != nil {
		resp["dev_code"] = *devCode
	}
	writeData(c, http.StatusOK, resp)
}

func (s *Server) resetPassword(c *gin.Context) {
	var req struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if !s.bindJSON(c, &req) {
		return
	}
	if err := s.Svc.ResetPassword(c.Request.Context(), req.Email, req.Code, req.NewPassword); err != nil {
		s.writeError(c, err)
		return
	}
	writeData(c, http.StatusOK, gin.H{"reset": true})
}
