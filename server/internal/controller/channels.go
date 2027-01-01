package controller

import (
	"net/http"
	"strconv"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/service/channel"
)

func channelResource(v channel.Channel) kube.Object {
	d, _ := kube.Lookup("channels")
	spec := kube.Map{"platform": v.Spec.Platform, "config": v.Spec.Config, "syncRules": v.Spec.SyncRules, "enabled": v.Spec.Enabled}
	o := kube.New(d, v.Namespace, v.ID, v.CreatedAt, spec, kube.Map{"state": v.State, "nodeRef": v.NodeName, "phase": v.Phase}, v.Spec.Platform, v.Spec.Enabled, v.State)
	o.Meta.Name = v.Name
	o.Meta.Version = strconv.FormatInt(v.Version, 10)
	return o
}

func (s *Server) channels(w http.ResponseWriter, r *http.Request, name, action string) {
	ctx, u := r.Context(), currentUser(r)
	if !u.IsAdmin() || resourceCredential(r) {
		kube.Error(w, 403, "namespace administrator required")
		return
	}
	if action != "" {
		kube.Error(w, 404, "unknown channel subresource")
		return
	}
	svc := s.service.ChannelService
	if r.Method == "DELETE" && name != "" {
		var opts struct {
			Preconditions struct {
				UID string `json:"uid"`
			} `json:"preconditions"`
		}
		if r.ContentLength != 0 && readMessageJSON(r, &opts) != nil {
			kube.Error(w, 400, "invalid delete options")
			return
		}
		if err := svc.Delete(ctx, u, name, opts.Preconditions.UID); err != nil {
			resourceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !(r.Method == "POST" && name == "" || r.Method == "PUT" && name != "") {
		kube.Error(w, 405, "unsupported channel operation")
		return
	}
	var req struct {
		APIVersion string        `json:"apiVersion"`
		Kind       string        `json:"kind"`
		Meta       kube.Metadata `json:"metadata"`
		Spec       channel.Input `json:"spec"`
		Status     kube.Map      `json:"status"`
	}
	// Do not store annotations (last-applied-configuration may contain a secret).
	if readMessageJSON(r, &req) != nil || req.APIVersion != kube.Version || req.Kind != "Channel" || !kube.ValidName(req.Meta.Name) ||
		req.Meta.Namespace != "" && req.Meta.Namespace != workspace.ID(ctx) || name != "" && name != req.Meta.Name {
		kube.Error(w, 400, "invalid channel resource")
		return
	}
	code := http.StatusCreated
	var version int64
	if name != "" {
		var err error
		version, err = strconv.ParseInt(req.Meta.Version, 10, 64)
		if err != nil || version <= 0 {
			kube.Error(w, 400, "metadata.resourceVersion required")
			return
		}
		code = http.StatusOK
	}
	saved, err := svc.Save(ctx, u, req.Meta.Name, req.Spec, version)
	if err != nil {
		resourceError(w, err)
		return
	}
	writeJSON(w, code, channelResource(saved))
}
