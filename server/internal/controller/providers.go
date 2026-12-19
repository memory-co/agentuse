package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/service/node"
	"github.com/memory-co/agentuse/server/internal/service/provider"
)

func providerResource(p provider.Provider, admin bool) kube.Object {
	if !admin {
		p.Spec.Options = nil
	}
	raw, _ := json.Marshal(p.Spec)
	var spec kube.Map
	_ = json.Unmarshal(raw, &spec)
	d, _ := kube.Lookup("providers")
	obj := kube.New(d, p.Namespace, p.ID, p.CreatedAt, spec, p.Status, p.Spec.Type, p.Spec.Account, p.Status.State)
	obj.Meta.Name = p.Name
	obj.Meta.Version = strconv.FormatInt(p.Status.UpdatedAt, 10)
	return obj
}

// Credentials are write-only. In particular, never persist last-applied annotations
// or echo decoding errors containing parts of the request.
func (s *Server) providers(w http.ResponseWriter, r *http.Request, name, action string) {
	ctx, u := r.Context(), currentUser(r)
	if !u.IsAdmin() || resourceCredential(r) {
		kube.Error(w, 403, "namespace administrator required")
		return
	}
	svc := s.service.ProviderService
	var result any
	var err error
	code := 200
	switch {
	case r.Method == "GET" && name != "" && action == "inventory":
		result, err = s.service.NodeService.Inventory(ctx, u, name, node.Selection{})
	case r.Method == "POST" && name != "" && (action == "discover" || action == "import"):
		var in node.Selection
		if readMessageJSON(r, &in) != nil {
			kube.Error(w, 400, "invalid resource selection")
			return
		}
		if action == "import" {
			result, err = s.service.NodeService.Import(ctx, u, name, in)
		} else {
			err = svc.Refresh(ctx, u, name, in.Region, in.Type)
			if err == nil {
				result, err = s.service.NodeService.Inventory(ctx, u, name, in)
			}
		}
	case r.Method == "POST" && name != "" && action == "verify":
		var v provider.Provider
		v, err = svc.Verify(ctx, u, name)
		result = providerResource(v, true)
	case r.Method == "DELETE" && action == "" && name != "":
		var opts struct {
			Preconditions struct {
				UID string `json:"uid"`
			} `json:"preconditions"`
		}
		if r.ContentLength != 0 && readMessageJSON(r, &opts) != nil {
			kube.Error(w, 400, "invalid delete options")
			return
		}
		err = svc.Delete(ctx, u, name, opts.Preconditions.UID)
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case action == "" && (r.Method == "POST" && name == "" || r.Method == "PUT" && name != ""):
		var req struct {
			APIVersion string          `json:"apiVersion"`
			Kind       string          `json:"kind"`
			Meta       kube.Metadata   `json:"metadata"`
			Spec       provider.Input  `json:"spec"`
			Status     provider.Status `json:"status"`
		}
		d, _ := kube.Lookup("providers")
		if readMessageJSON(r, &req) != nil || req.APIVersion != d.Version() || req.Kind != d.Kind || !kube.ValidName(req.Meta.Name) || req.Meta.Namespace != "" && req.Meta.Namespace != workspace.ID(ctx) || name != "" && name != req.Meta.Name {
			kube.Error(w, 400, "invalid provider resource")
			return
		}
		var version int64
		if name == "" {
			code = 201
		} else {
			version, err = strconv.ParseInt(req.Meta.Version, 10, 64)
			if err != nil || version <= 0 {
				kube.Error(w, 400, "metadata.resourceVersion required")
				return
			}
		}
		var v provider.Provider
		v, err = svc.Save(ctx, u, req.Meta.Name, req.Spec, name == "", version)
		result = providerResource(v, true)
	default:
		kube.Error(w, 405, "unsupported provider operation")
		return
	}
	if errors.Is(err, provider.ErrInUse) {
		kube.Error(w, 409, err.Error())
		return
	}
	if err != nil {
		resourceError(w, err)
		return
	}
	writeJSON(w, code, result)
}
