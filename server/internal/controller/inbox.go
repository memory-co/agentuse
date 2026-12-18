package controller

import (
	"net/http"
	"strconv"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	entries, err := s.service.ConversationService.Inbox(r.Context(), currentUser(r), 100)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleUnreadChildren(w http.ResponseWriter, r *http.Request) {
	ids, err := s.service.ConversationService.UnreadChildren(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ids)
}

func (s *Server) handleReadInbox(w http.ResponseWriter, r *http.Request) {
	var input sdk.ReadInboxRequest
	if err := readMessageJSON(r, &input); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.service.ConversationService.MarkInboxRead(r.Context(), currentUser(r), r.PathValue("id"), input.MessageSeq); err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleConversationMembers(w http.ResponseWriter, r *http.Request) {
	members, err := s.service.ConversationService.ConversationMembers(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, members)
}

func (s *Server) handleConversationMemberCandidates(w http.ResponseWriter, r *http.Request) {
	candidates, err := s.service.ConversationService.MemberCandidates(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, candidates)
}

func (s *Server) handleSetConversationMember(w http.ResponseWriter, r *http.Request) {
	if err := s.service.ConversationService.SetMember(r.Context(), currentUser(r), r.PathValue("id"), r.PathValue("user_id"), r.Method == http.MethodPut); err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMyDecisions(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	view := params.Get("view")
	if view == "" {
		view = "pending"
	}
	page := 1
	if params.Has("page") {
		page, _ = strconv.Atoi(params.Get("page"))
	}
	if (view != "pending" && view != "replied" && view != "count" && view != "all") || page < 1 || page > 100000000 {
		writeErr(w, 400, "invalid decision view or page")
		return
	}
	filters, ok := readFilterGroups[sdk.DecisionFilterGroups](w, r)
	if !ok {
		return
	}
	data, err := s.service.DecisionService.Personal(r.Context(), s.service.DB, currentUser(r).ID, view, page, filters)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, data)
}
