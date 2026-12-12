package controller

import (
	"errors"
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/item"
)

func (s *Server) handleItemComment(w http.ResponseWriter, r *http.Request) {
	id, err := issueID(r.PathValue("issue_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	var request sdk.CreateItemCommentRequest
	if err := readMessageJSON(r, &request); err != nil {
		s.serviceErr(w, err)
		return
	}
	comment, err := s.service.ItemService.CreateComment(r.Context(), currentUser(r), id, request)
	if errors.Is(err, item.ErrCommentConflict) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}
