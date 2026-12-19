package controller

import (
	"net/http"
	"strings"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func workspaceRoute(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("workspace_id")
		if id == "" {
			id = workspace.DefaultID
		}
		next(w, r.WithContext(workspace.WithID(r.Context(), id)))
	}
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	items, err := s.service.WorkspaceService.List(r.Context(), currentUser(r).ID)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	var req sdk.CreateWorkspaceRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	item, err := s.service.WorkspaceService.Create(r.Context(), currentUser(r).ID, req.Name)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 201, item)
}

func (s *Server) handleUpdateItemDefinition(w http.ResponseWriter, r *http.Request) {
	var input sdk.UpdateItemDefinitionRequest
	if err := readMessageJSON(r, &input); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	item, err := s.service.WorkspaceService.UpdateItemDefinition(r.Context(), currentUser(r).ID, input)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	s.service.BrowserChanges.PublishWorkspace(notification.Change{WorkspaceID: item.ID, Resource: "workspaces", ID: item.ID})
	writeJSON(w, 200, item)
}

// Aliases reuse the registered item handlers and their workspace authorization.
func (s *Server) handleWorkspaceItemAlias(w http.ResponseWriter, r *http.Request) {
	id, code := r.PathValue("workspace_id"), r.PathValue("item_code")
	if !s.matchesItemCode(r, id, code) {
		s.handleUnknownAPI(w, r)
		return
	}
	prefix := "/api/workspaces/" + id + "/"
	next := r.Clone(r.Context())
	next.URL.Path = prefix + "items" + strings.TrimPrefix(r.URL.Path, prefix+code)
	next.URL.RawPath = ""
	s.mux.ServeHTTP(w, next)
}

func (s *Server) matchesItemCode(r *http.Request, id, code string) bool {
	if s.service == nil || !workspace.ValidItemCode(code) {
		return false
	}
	entry, ok := s.service.RouterService.Resolve(r.Context(), id, code)
	return ok && entry.Module == "item" && entry.Category == "" && entry.Path == code
}

func (s *Server) handleWorkspaceMember(w http.ResponseWriter, r *http.Request) {
	var req sdk.WorkspaceMemberRequest
	if r.Method != http.MethodDelete {
		if err := readJSON(r, &req); err != nil || req.Role == "" {
			writeErr(w, 400, "workspace member role is required")
			return
		}
	}
	if err := s.service.WorkspaceService.ChangeMember(r.Context(), workspace.ID(r.Context()), currentUser(r).ID, r.PathValue("id"), req.Role); err != nil {
		s.serviceErr(w, err)
		return
	}
	s.service.BrowserChanges.Publish(notification.Change{WorkspaceID: workspace.ID(r.Context()), Resource: "users", ID: r.PathValue("id")})
	w.WriteHeader(204)
}
