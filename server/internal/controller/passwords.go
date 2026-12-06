package controller

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	userservice "github.com/memory-co/agentuse/server/internal/service/user"
)

type emailLoginBody struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	NewPassword string `json:"new_password,omitempty"`
}

type emailLoginResult struct {
	PasswordChangeRequired bool `json:"password_change_required"`
}

type setupPasswordBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type inviteUserBody struct {
	Email string `json:"email"`
	Role  string `json:"role,omitempty" enum:"admin,user"`
}

type userInvitation struct {
	User            agentuse.User `json:"user"`
	OneTimePassword string        `json:"one_time_password"`
	LoginURL        string        `json:"login_url"`
}

type passwordAttempts struct {
	mu     sync.Mutex
	minute int64
	counts map[string]int
}

func (a *passwordAttempts) allow(address, email string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	key := host + "|" + strings.ToLower(strings.TrimSpace(email))
	a.mu.Lock()
	defer a.mu.Unlock()
	minute := time.Now().Unix() / 60
	if a.counts == nil || a.minute != minute {
		a.counts = make(map[string]int)
		a.minute = minute
	}
	if a.counts[key] >= 15 || len(a.counts) >= 4096 && a.counts[key] == 0 {
		return false
	}
	a.counts[key]++
	return true
}

func readCredentials(w http.ResponseWriter, r *http.Request, body any) bool {
	w.Header().Set("Cache-Control", "no-store")
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		writeErr(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	if err := readJSON(r, body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func (s *Server) allowPasswordCheck(w http.ResponseWriter) bool {
	select {
	case s.passwordChecks <- struct{}{}:
		return true
	default:
		writeErr(w, http.StatusTooManyRequests, "try again shortly")
		return false
	}
}

func (s *Server) handleEmailLogin(w http.ResponseWriter, r *http.Request) {
	var req emailLoginBody
	if !readCredentials(w, r, &req) {
		return
	}
	if len(strings.TrimSpace(req.Email)) > 254 {
		writeErr(w, http.StatusUnauthorized, userservice.ErrInvalidCredentials.Error())
		return
	}
	if !s.passwordAttempts.allow(r.RemoteAddr, req.Email) {
		writeErr(w, http.StatusTooManyRequests, "try again shortly")
		return
	}
	if !s.allowPasswordCheck(w) {
		return
	}
	defer func() { <-s.passwordChecks }()
	token, err := s.service.UserService.PasswordLogin(r.Context(), req.Email, req.Password, req.NewPassword)
	if errors.Is(err, userservice.ErrPasswordChange) {
		writeJSON(w, http.StatusOK, emailLoginResult{PasswordChangeRequired: true})
		return
	}
	if err != nil {
		s.passwordError(w, err)
		return
	}
	s.setCookie(w, token, int(userservice.BrowserSessionAge.Seconds()))
	writeJSON(w, http.StatusOK, emailLoginResult{})
}

func (s *Server) handleSetUpPassword(w http.ResponseWriter, r *http.Request) {
	var req setupPasswordBody
	if !readCredentials(w, r, &req) {
		return
	}
	principal, err := s.service.UserService.UserByToken(r.Context(), requestToken(r))
	if err != nil || principal.ID != currentUser(r).ID {
		writeErr(w, http.StatusForbidden, "configure email sign-in from your own account")
		return
	}
	if principal.Email != "" {
		s.passwordError(w, userservice.ErrPasswordConfigured)
		return
	}
	if !s.allowPasswordCheck(w) {
		return
	}
	defer func() { <-s.passwordChecks }()
	token, err := s.service.UserService.SetUpPassword(r.Context(), principal.ID, req.Email, req.Password)
	if err != nil {
		s.passwordError(w, err)
		return
	}
	s.setCookie(w, token, int(userservice.BrowserSessionAge.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleInviteUser(w http.ResponseWriter, r *http.Request) {
	var req inviteUserBody
	if !readCredentials(w, r, &req) {
		return
	}
	if req.Role == "" {
		req.Role = agentuse.RoleUser
	}
	if req.Role != agentuse.RoleUser && req.Role != agentuse.RoleAdmin {
		writeErr(w, http.StatusBadRequest, "invalid workspace role")
		return
	}
	u, password, err := s.service.UserService.InviteUser(r.Context(), req.Email, req.Role)
	if err != nil {
		s.passwordError(w, err)
		return
	}
	loginURL := s.cfg.PublicURL + "/" + workspace.ID(r.Context()) + "/explorer"
	writeJSON(w, http.StatusCreated, userInvitation{User: u, OneTimePassword: password, LoginURL: loginURL})
}

func (s *Server) passwordError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, userservice.ErrEmailInUse), errors.Is(err, userservice.ErrPasswordConfigured):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, userservice.ErrInvalidCredentials):
		writeErr(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, userservice.ErrInvalidEmail), errors.Is(err, userservice.ErrInvalidPassword):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		s.log.Printf("email sign-in: %v", err)
		writeErr(w, http.StatusInternalServerError, "could not complete the request")
	}
}
