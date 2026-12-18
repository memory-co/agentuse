package controller

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/view"
)

// List requests use the same condition types as stored views. Reject null,
// repeated parameters and malformed groups instead of returning all records.
func readFilterGroups[G interface {
	~[][]C
	Valid() bool
}, C any](w http.ResponseWriter, r *http.Request) (G, bool) {
	raw, ok := r.URL.Query()["filters"]
	if !ok {
		return nil, true
	}
	var groups G
	if len(raw) == 1 {
		d := json.NewDecoder(strings.NewReader(raw[0]))
		d.DisallowUnknownFields()
		if d.Decode(&groups) == nil && groups != nil && d.Decode(new(any)) == io.EOF && groups.Valid() {
			return groups, true
		}
	}
	writeErr(w, http.StatusBadRequest, "invalid filter groups")
	return nil, false
}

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

func (s *Server) handleUpdateViewFilters(w http.ResponseWriter, r *http.Request) {
	var input sdk.UpdateViewFilters
	if err := readJSON(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.service.ViewService.UpdateFilters(r.Context(), currentUser(r).ID, r.PathValue("key"), r.Header.Get(actAsHeader) == "", input)
	s.writeView(w, http.StatusOK, result, err)
}

func (s *Server) handleDeleteView(w http.ResponseWriter, r *http.Request) {
	if err := s.service.ViewService.Delete(r.Context(), currentUser(r).ID, r.PathValue("key"), r.Header.Get(actAsHeader) == ""); err != nil {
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
