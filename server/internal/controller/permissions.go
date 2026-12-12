package controller

import (
	"net/http"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

// The only authority for these routes is the authenticated namespace member.
// Never accept an owner, namespace or resource kind in the request body.
func (s *Server) resourceAccess(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, u, id := r.Context(), currentUser(r), r.PathValue("id")
		p := s.service.PermissionService
		if r.Method == http.MethodGet {
			grants, err := p.ListAccess(ctx, u, kind, id)
			if err != nil {
				s.serviceErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, sdk.ResourceAccess{Access: grants})
			return
		}
		var body sdk.ResourceAccess
		if err := readMessageJSON(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := p.SetAccess(ctx, u, kind, id, body.Access, nil); err != nil {
			s.serviceErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
