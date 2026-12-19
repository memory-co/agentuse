package controller

import (
	"context"
	"errors"
	"net/http"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

func (s *Server) handleRoutes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ns := workspace.ID(ctx)
	service := s.service.RouterService
	var result []sdk.Route
	var err error
	switch r.Method {
	case http.MethodGet:
		result, err = service.List(ctx, ns)
	case http.MethodPut:
		var input sdk.UpdateRoutes
		if err = readMessageJSON(r, &input); err == nil {
			result, err = service.Update(ctx, currentUser(r).ID, input.Routes)
		}
	case http.MethodDelete:
		err = service.Delete(ctx, currentUser(r).ID, r.PathValue("module"), r.PathValue("category"))
	}
	if errors.Is(err, router.ErrInUse) {
		writeErr(w, 409, err.Error())
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if r.Method != http.MethodGet {
		s.service.BrowserChanges.PublishWorkspace(notification.Change{WorkspaceID: ns, Resource: "workspaces", ID: ns})
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(204)
		return
	}
	writeJSON(w, 200, result)
}

func categoryScope(module string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, err := listContext(r, module)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		next(w, r.WithContext(ctx))
	}
}

func listContext(r *http.Request, module string) (context.Context, error) {
	q := r.URL.Query()
	if module == "view" {
		module = q.Get("kind")
	}
	if module == "device" {
		module = "node"
	}
	values, ok := q["category"]
	if !ok {
		return r.Context(), nil
	}
	if len(values) != 1 || !workspace.ValidCategory(values[0]) || !router.SupportsCategory(module) {
		return nil, router.ErrCategory
	}
	return router.WithCategory(r.Context(), module, values[0]), nil
}

func (s *Server) handleSetCategory(module, param string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Category *string `json:"category"`
		}
		if readJSON(r, &in) != nil || in.Category == nil {
			writeErr(w, 400, "category is required")
			return
		}
		ctx, u, id, category := r.Context(), currentUser(r), r.PathValue(param), *in.Category
		var err error
		switch module {
		case "item":
			var n int64
			if n, err = itemID(id); err == nil {
				err = s.service.ItemService.SetCategory(ctx, u, n, category)
			}
		case "agent":
			err = s.service.AgentService.SetCategory(ctx, u, id, category)
		case "node":
			err = s.service.NodeService.SetCategory(ctx, u, id, category)
		case "device":
			err = s.service.ClientService.SetCategory(ctx, u, id, category)
		case "asset":
			err = s.service.AssetService.SetCategory(ctx, u, id, category)
		case "page":
			err = s.service.PageService.SetCategory(ctx, u, id, category)
		}
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		s.service.BrowserChanges.PublishWorkspace(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: module + "s"})
		w.WriteHeader(http.StatusNoContent)
	}
}
