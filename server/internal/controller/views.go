package controller

import (
	"errors"
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/view"
)

func (s *Server) handleListViews(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	kind := query.Get("kind")
	if !allowView(w, r, kind) {
		return
	}
	result, err := s.service.ViewService.List(r.Context(), currentUser(r).ID, kind, query.Get("key"))
	s.writeView(w, http.StatusOK, result, err)
}

func (s *Server) handleSaveView(w http.ResponseWriter, r *http.Request) {
	var input sdk.SaveView
	if err := readJSON(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !allowView(w, r, input.Kind) {
		return
	}
	result, created, err := s.service.ViewService.Save(r.Context(), currentUser(r).ID, input)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	s.writeView(w, status, result, err)
}

func (s *Server) handleUpdateIssueViewFilters(w http.ResponseWriter, r *http.Request) {
	var input sdk.UpdateIssueViewFilters
	if err := readJSON(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.service.ViewService.UpdateIssueFilters(r.Context(), currentUser(r).ID, r.PathValue("key"), input.Filters)
	s.writeView(w, http.StatusOK, result, err)
}

func (s *Server) handleDeleteIssueView(w http.ResponseWriter, r *http.Request) {
	if err := s.service.ViewService.DeleteIssue(r.Context(), currentUser(r).ID, r.PathValue("key")); err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func allowView(w http.ResponseWriter, r *http.Request, kind string) bool {
	if view.PersonalKind(kind) && r.Header.Get(actAsHeader) != "" {
		writeErr(w, http.StatusForbidden, "personal views of this kind belong to the signed-in account")
		return false
	}
	return true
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
