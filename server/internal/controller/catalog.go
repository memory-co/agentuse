package controller

import (
	"errors"
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/catalog"
)

func (s *Server) writeCatalog(w http.ResponseWriter, status int, result any, err error) {
	if errors.Is(err, catalog.ErrInvalid) {
		writeErr(w, 400, err.Error())
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if status == 204 {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, result)
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.Catalog.Overview(r.Context(), currentUser(r))
	s.writeCatalog(w, 200, result, err)
}
func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.Catalog.Models(r.Context(), currentUser(r))
	s.writeCatalog(w, 200, result, err)
}
func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		result, err := s.service.Catalog.Assets(r.Context(), currentUser(r))
		s.writeCatalog(w, 200, result, err)
		return
	}
	var input sdk.CreateAssetReference
	if err := readJSON(r, &input); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	result, err := s.service.Catalog.AddAsset(r.Context(), currentUser(r), input)
	s.writeCatalog(w, 201, result, err)
}

func (s *Server) handleDropAsset(w http.ResponseWriter, r *http.Request) {
	s.writeCatalog(w, 204, nil, s.service.Catalog.DropAsset(r.Context(), currentUser(r), r.PathValue("id")))
}

func (s *Server) handleIssueViews(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		result, err := s.service.Catalog.IssueViews(r.Context(), currentUser(r))
		s.writeCatalog(w, 200, result, err)
		return
	}
	var input sdk.SaveIssueView
	if err := readJSON(r, &input); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	result, err := s.service.Catalog.SaveIssueView(r.Context(), currentUser(r), input)
	s.writeCatalog(w, 201, result, err)
}
