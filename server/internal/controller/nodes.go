package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/service/node"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func (s *Server) nodeRows(r *http.Request, d kube.Resource, name string) ([]kube.Object, error) {
	ctx, u := r.Context(), currentUser(r)
	service := s.service.NodeService
	f := node.Filter{Name: name}
	if name == "" {
		q := r.URL.Query()
		if raw := q.Get("filters"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &f.Groups); err != nil {
				return nil, errors.New("invalid node filters")
			}
		}
		f.Parent, f.Ancestor = q.Get("parentRef"), q.Get("ancestorRef")
		for key, dst := range map[string]*int{"depth": &f.Depth, "maxDepth": &f.MaxDepth} {
			if q.Has(key) {
				val, err := strconv.Atoi(q.Get(key))
				if err != nil || val <= 0 {
					return nil, errors.New("expected a positive depth")
				}
				*dst = val
			}
		}
	}
	rows, err := service.List(ctx, u, f)
	if err != nil {
		return nil, err
	}
	statuses, err := service.Statuses(ctx, u, rows)
	if err != nil {
		return nil, err
	}
	result := make([]kube.Object, 0, len(rows))
	for _, n := range rows {
		raw, err := json.Marshal(node.Spec(n))
		if err != nil {
			return nil, err
		}
		var spec kube.Map
		if err := json.Unmarshal(raw, &spec); err != nil {
			return nil, err
		}
		spec["category"] = n.Category
		managed := n.Owner == u.ID || u.IsAdmin()
		if !managed {
			for _, k := range []string{"containers", "initContainers", "cloudProfileRef", "volumes"} {
				delete(spec, k)
			}
		}
		status := statuses[n.ID]
		obj := kube.New(d, n.Namespace, n.ID, n.CreatedAt, spec, status, n.Type, n.Provider, status["phase"])
		obj.Meta.Name = n.Name
		obj.Managed = managed
		if n.ParentNodeID != nil && spec["deletionPolicy"] == "cascade" {
			obj.Meta.OwnerReferences = []kube.Map{{"apiVersion": kube.Version, "kind": "Node", "name": spec["parentRef"], "uid": *n.ParentNodeID, "controller": false, "blockOwnerDeletion": true}}
		}
		result = append(result, obj)
	}
	return result, nil
}

func (s *Server) nodeAction(w http.ResponseWriter, r *http.Request, name, action string) {
	ctx, u := r.Context(), currentUser(r)
	svc := s.service.NodeService
	n, err := svc.Get(ctx, u, name)
	if err != nil {
		resourceError(w, err)
		return
	}
	managed := n.Owner == u.ID || u.IsAdmin()
	if action == "access" && (r.Method == "GET" || r.Method == "PUT") {
		r.SetPathValue("id", n.ID)
		s.resourceAccess(permission.Node)(w, r)
		return
	}
	if r.Method == "GET" {
		switch action {
		case "ancestors":
			rows, err := svc.List(ctx, u, node.Filter{AncestorsOf: name})
			if err != nil {
				resourceError(w, err)
				return
			}
			refs := []kube.Map{}
			for _, p := range rows {
				refs = append(refs, kube.Map{"name": p.Name, "uid": p.ID})
			}
			writeJSON(w, 200, refs)
			return
		case "status", "components", "containers", "connections", "harnesses", "ports":
			d, _ := kube.Lookup("nodes")
			rows, err := s.nodeRows(r, d, name)
			if err != nil {
				resourceError(w, err)
				return
			}
			if len(rows) != 1 {
				kube.Error(w, 404, "node not found")
				return
			}
			if action == "status" {
				writeJSON(w, 200, rows[0].Status)
			} else {
				writeJSON(w, 200, rows[0].Status[action])
			}
			return
		case "events":
			if !managed {
				resourceError(w, permission.ErrForbidden)
				return
			}
			rows, err := s.service.OperationService.History(ctx, s.service.DB, "node", n.ID, 100)
			if err != nil {
				resourceError(w, err)
				return
			}
			items := []kube.Map{}
			for _, o := range rows {
				items = append(items, kube.Map{"id": o.ID, "action": o.Action, "status": o.Status, "actorType": o.ActorType, "actorID": o.ActorID, "runID": o.RunID, "coordinatorConversationID": o.CoordinatorConversationID, "executorConversationID": o.ExecutorConversationID, "createdAt": o.CreatedAt, "finishedAt": o.FinishedAt, "error": o.Error})
			}
			writeJSON(w, 200, items)
			return
		case "logs":
			logs, err := svc.Logs(ctx, u, n, r.URL.Query().Get("container"), r.URL.Query().Get("previous") == "true")
			if err != nil {
				resourceError(w, err)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(logs))
			return
		}
	}
	if !managed {
		resourceError(w, permission.ErrForbidden)
		return
	}
	parts := strings.Split(action, "/")
	switch {
	case r.Method == "PUT" && action == "category":
		r.SetPathValue("id", n.ID)
		s.handleSetCategory("node", "id")(w, r)
		return
	case r.Method == "POST" && action == "connections":
		var req struct {
			DeviceID string `json:"deviceID"`
		}
		if err := readMessageJSON(r, &req); err != nil || req.DeviceID == "" {
			kube.Error(w, 400, "deviceID required")
			return
		}
		err = svc.Link(ctx, u, name, req.DeviceID, true)
	case r.Method == "DELETE" && len(parts) == 2 && parts[0] == "connections":
		err = svc.Link(ctx, u, name, parts[1], false)
	case r.Method == "POST" && len(parts) == 3 && parts[0] == "connections" && parts[2] == "reset":
		if err := svc.Connected(ctx, n, parts[1]); err != nil {
			resourceError(w, err)
			return
		}
		r.SetPathValue("id", parts[1])
		s.handleResetDevice(w, r)
		return
	case r.Method == "POST" && (action == "start" || action == "stop" || action == "restart" || action == "renew"):
		var req struct {
			TTLMinutes *int `json:"ttlMinutes"`
		}
		if r.ContentLength != 0 {
			if err := readMessageJSON(r, &req); err != nil {
				resourceError(w, err)
				return
			}
		}
		id, err := svc.Action(ctx, u, name, n.ID, action, r.Header.Get("Idempotency-Key"), req.TTLMinutes)
		if err != nil {
			resourceError(w, err)
			return
		}
		writeJSON(w, 202, kube.Map{"operationID": id})
		return
	default:
		kube.Error(w, 405, "unsupported node action")
		return
	}
	if err != nil {
		resourceError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) nodeProfiles(w http.ResponseWriter, r *http.Request, name, action string) {
	svc := s.service.NodeService
	ctx, u := r.Context(), currentUser(r)
	if r.Method == "POST" && name != "" && action == "sync" {
		count, err := svc.Sync(ctx, u, name)
		if err != nil {
			resourceError(w, err)
			return
		}
		writeJSON(w, 200, kube.Map{"count": count})
		return
	}
	if r.Method != "GET" || name != "" || action != "" {
		kube.Error(w, 405, "unsupported profile request")
		return
	}
	list, err := svc.Profiles(ctx, u)
	if err != nil {
		resourceError(w, err)
		return
	}
	result := []kube.Map{}
	for _, p := range list {
		result = append(result, kube.Map{"name": p.Name, "provider": p.Provider, "region": p.Region})
	}
	writeJSON(w, 200, result)
}

// Run credentials never receive general node, access or device administration.
func (s *Server) agentNodeRequest(w http.ResponseWriter, r *http.Request, d kube.Resource, name, action string) {
	if os.Getenv("AGENTUSE_NODE_AGENT_ACTIONS") != "1" || r.Method != "POST" {
		resourceError(w, permission.ErrForbidden)
		return
	}
	req, err := s.executionRequest(r)
	if err != nil || currentSource(req) == nil || currentSource(req).User.ID != currentSource(req).DeviceUserID {
		resourceError(w, permission.ErrForbidden)
		return
	}
	if name == "" && action == "" {
		s.writeResource(w, req, d, name)
		return
	}
	if name != "" && (action == "stop" || action == "renew" || action == "start" || action == "restart") {
		s.nodeAction(w, req, name, action)
		return
	}
	resourceError(w, permission.ErrForbidden)
}
