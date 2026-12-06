package controller

import "net/http"

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.Catalog.Overview(r.Context(), currentUser(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.Catalog.Models(r.Context(), currentUser(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, result)
}
