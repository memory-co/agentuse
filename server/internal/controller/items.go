package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	itemservice "github.com/memory-co/agentuse/server/internal/service/item"
)

func itemID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 10000000 || id > 99999999 || strconv.FormatInt(id, 10) != raw {
		return 0, database.ErrNotFound
	}
	return id, nil
}

func itemCursor(r *http.Request, key string) (int64, error) {
	raw, ok := r.URL.Query()[key]
	if !ok {
		return 0, nil
	}
	if len(raw) == 1 {
		n, err := strconv.ParseInt(raw[0], 10, 64)
		if err == nil && n >= 0 {
			return n, nil
		}
	}
	return 0, fmt.Errorf("%s must be a nonnegative integer", key)
}

func (s *Server) handleItemList(w http.ResponseWriter, r *http.Request) {
	before, err := itemCursor(r, "before")
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	q := r.URL.Query()
	for key := range q {
		switch key {
		case "category", "before", "scope", "status", "created_by", "follower", "match_any_person", "filters", "search", "unbound":
		default:
			writeErr(w, http.StatusBadRequest, "unknown query parameter: "+key)
			return
		}
	}
	filter := itemservice.ListFilter{
		Scope: q.Get("scope"), Status: q.Get("status"), Search: strings.TrimSpace(q.Get("search")),
		ItemPeopleFilter: sdk.ItemPeopleFilter{
			CreatedBy: q.Get("created_by"), Follower: q.Get("follower"),
		},
	}
	if raw := q.Get("unbound"); raw != "" {
		filter.Unbound, err = strconv.ParseBool(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "unbound must be a boolean")
			return
		}
	}
	if raw := q.Get("filters"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &filter.Filters); err != nil || filter.Filters == nil || !filter.Filters.Valid() {
			writeErr(w, http.StatusBadRequest, "invalid item filter groups")
			return
		}
	}
	if raw := q.Get("match_any_person"); raw != "" {
		filter.MatchAnyPerson, err = strconv.ParseBool(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "match_any_person must be a boolean")
			return
		}
	}
	if (filter.Scope != "" && filter.Scope != "all" && filter.Scope != "mine" && filter.Scope != "participating") ||
		(filter.Status != "" && filter.Status != "all" && filter.Status != "open" && filter.Status != "closed") {
		writeErr(w, 400, "invalid item filter")
		return
	}
	out, err := s.service.ItemService.List(r.Context(), currentUser(r), before, filter)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var req sdk.CreateItemRequest
	if err := readMessageJSON(r, &req); err != nil {
		s.serviceErr(w, err)
		return
	}
	out, err := s.service.ItemService.Create(r.Context(), currentUser(r), currentSource(r), req)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 201, out)
}

func (s *Server) handleItem(w http.ResponseWriter, r *http.Request) {
	id, err := itemID(r.PathValue("item_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	ctx, u, source := r.Context(), currentUser(r), currentSource(r)
	var out any
	pattern := strings.Replace(r.Pattern, " /api/workspaces/{workspace_id}/", " /api/", 1)
	switch pattern {
	case "GET /api/items/{item_id}":
		out, err = s.service.ItemService.Get(ctx, u, source, id)
	case "PUT /api/items/{item_id}/conversation":
		var input sdk.BindItemConversation
		if err = readJSON(r, &input); err == nil {
			out, err = s.service.ItemService.Bind(ctx, u, id, input)
		}
	case "POST /api/items/{item_id}/close", "POST /api/items/{item_id}/reopen":
		out, err = s.service.ItemService.SetClosed(ctx, u, id, pattern == "POST /api/items/{item_id}/close")
	case "DELETE /api/items/{item_id}":
		recursive := r.URL.Query().Get("recursive")
		if recursive != "" && recursive != "false" && recursive != "true" {
			writeErr(w, 400, "recursive must be true or false")
			return
		}
		if err = s.service.ItemService.Delete(ctx, u, id, recursive == "true"); err != nil {
			s.serviceErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case "PATCH /api/items/{item_id}/body":
		var req sdk.ItemBodyRequest
		if err = readMessageJSON(r, &req); err == nil {
			out, err = s.service.ItemService.EditBody(ctx, u, source, id, req)
		}
	case "GET /api/items/{item_id}/versions":
		var before int64
		if before, err = itemCursor(r, "before"); err == nil {
			out, err = s.service.ItemService.ListVersions(ctx, u, source, id, before)
		}
	case "GET /api/items/{item_id}/versions/{version}":
		var version int64
		version, err = strconv.ParseInt(r.PathValue("version"), 10, 64)
		if err != nil || version <= 0 {
			writeErr(w, 400, "version must be a positive integer")
			return
		}
		out, err = s.service.ItemService.GetVersion(ctx, u, source, id, version)
	case "GET /api/items/{item_id}/messages":
		out, err = s.service.ItemService.Messages(ctx, u, source, id)
	case "GET /api/items/{item_id}/updates":
		var before int64
		if before, err = itemCursor(r, "before"); err == nil {
			out, err = s.service.ItemService.ListUpdates(ctx, u, source, id, before)
		}
	case "GET /api/items/{item_id}/updates/{update_id}":
		out, err = s.service.ItemService.GetUpdate(ctx, u, source, id, r.PathValue("update_id"))
	case "POST /api/items/{item_id}/updates", "PATCH /api/items/{item_id}/updates/{update_id}":
		var req sdk.ItemUpdateRequest
		if err = readMessageJSON(r, &req); err == nil {
			out, err = s.service.ItemService.SaveUpdate(ctx, u, source, id, r.PathValue("update_id"), req)
		}
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	status := http.StatusOK
	if pattern == "POST /api/items/{item_id}/updates" {
		status = http.StatusCreated
	}
	writeJSON(w, status, out)
}

func (s *Server) handleConversationItem(w http.ResponseWriter, r *http.Request) {
	out, err := s.service.ItemService.ForConversation(r.Context(), currentUser(r), currentSource(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleItemRelations(w http.ResponseWriter, r *http.Request) {
	id, err := itemID(r.PathValue("item_id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if r.Method == http.MethodGet {
		out, err := s.service.ItemService.Related(r.Context(), currentUser(r), id)
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		writeJSON(w, 200, out)
		return
	}
	relatedID, err := itemID(r.PathValue("related_id"))
	if err == nil {
		err = s.service.ItemService.ChangeRelation(r.Context(), currentUser(r), id, relatedID, r.Method == http.MethodPut)
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
