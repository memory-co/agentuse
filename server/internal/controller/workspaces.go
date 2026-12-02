package controller

import (
	"net/http"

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

func (s *Server) handleRenameWorkspace(w http.ResponseWriter, r *http.Request) {
	var req sdk.CreateWorkspaceRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	item, err := s.service.WorkspaceService.Rename(r.Context(), workspace.ID(r.Context()), currentUser(r).ID, req.Name)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, item)
}
