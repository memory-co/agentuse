package controller

import (
	"errors"
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/view"
)

func (s *Server) handleIssueViews(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		result, err := s.service.ViewService.IssueViews(r.Context(), currentUser(r))
		s.writeView(w, http.StatusOK, result, err)
		return
	}
	var input sdk.SaveIssueView
	if err := readJSON(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.service.ViewService.SaveIssueView(r.Context(), currentUser(r), input)
	s.writeView(w, http.StatusCreated, result, err)
}

func (s *Server) personalNavigation(next http.HandlerFunc) http.HandlerFunc {
	authenticated := s.auth(next)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(actAsHeader) != "" {
			writeErr(w, http.StatusForbidden, "navigation views belong to the signed-in account")
			return
		}
		authenticated(w, r)
	}
}

func (s *Server) handleNavigationView(w http.ResponseWriter, r *http.Request) {
	surface, userID := r.PathValue("surface"), currentUser(r).ID
	if r.Method == http.MethodGet {
		result, err := s.service.ViewService.Navigation(r.Context(), userID, surface)
		s.writeView(w, http.StatusOK, result, err)
		return
	}
	var input sdk.NavigationView
	if err := readJSON(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.service.ViewService.SaveNavigation(r.Context(), userID, surface, input)
	s.writeView(w, http.StatusOK, result, err)
}

func (s *Server) writeView(w http.ResponseWriter, status int, result any, err error) {
	if errors.Is(err, view.ErrInvalid) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, status, result)
}
