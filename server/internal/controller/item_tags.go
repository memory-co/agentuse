package controller

import (
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func (s *Server) handleItemTags(w http.ResponseWriter, r *http.Request) {
	out, err := s.service.ItemService.Tags(r.Context())
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleItemTagAssignment(w http.ResponseWriter, r *http.Request) {
	id, err := issueID(r.PathValue("issue_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	ctx, user := r.Context(), currentUser(r)
	if r.Method == http.MethodDelete {
		if err := s.service.ItemService.RemoveTag(ctx, user, id, r.PathValue("tag_id")); err != nil {
			s.serviceErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var request sdk.AddItemTagRequest
	if err := readMessageJSON(r, &request); err != nil {
		s.serviceErr(w, err)
		return
	}
	tag, err := s.service.ItemService.AddTag(ctx, user, id, request.Name)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tag)
}
