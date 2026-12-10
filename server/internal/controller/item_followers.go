package controller

import (
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func (s *Server) handleItemFollowers(w http.ResponseWriter, r *http.Request) {
	id, err := issueID(r.PathValue("issue_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	ctx, user := r.Context(), currentUser(r)
	if r.Method == http.MethodGet {
		followers, err := s.service.ItemService.Followers(ctx, user, id)
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, followers)
		return
	}

	var request sdk.SetItemFollowerRequest
	if r.Method == http.MethodPut {
		if err := readMessageJSON(r, &request); err != nil {
			s.serviceErr(w, err)
			return
		}
		if request.Level == "" {
			writeErr(w, http.StatusBadRequest, "level is required")
			return
		}
	}
	if err := s.service.ItemService.SetFollower(ctx, user, id, r.PathValue("user_id"), request.Level); err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleItemInbox(w http.ResponseWriter, r *http.Request) {
	entries, err := s.service.ItemService.Inbox(r.Context(), currentUser(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleReadItemInbox(w http.ResponseWriter, r *http.Request) {
	id, err := issueID(r.PathValue("issue_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	var request sdk.ReadItemInboxRequest
	if err := readMessageJSON(r, &request); err != nil {
		s.serviceErr(w, err)
		return
	}
	if err := s.service.ItemService.MarkInboxRead(r.Context(), currentUser(r), id, request.ActivitySeq, request.Kind); err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
