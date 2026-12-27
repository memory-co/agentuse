package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/agent"
	"github.com/memory-co/agentuse/server/internal/service/item"
	"github.com/memory-co/agentuse/server/internal/service/operation"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func (s *Server) cloudRoutes() {
	for _, path := range []string{"/version", "/api", "/apis", "/api/v1", "/apis/" + kube.Group, kube.Prefix} {
		s.mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, kube.Discovery(path)) })
	}
	s.mux.HandleFunc("GET /openapi/v2", kube.OpenAPI)
	s.mux.HandleFunc("GET /openapi/v3", func(w http.ResponseWriter, r *http.Request) { kube.Error(w, 404, "Use /openapi/v2") })
	s.mux.HandleFunc(kube.Core, s.cloudEndpoint)
	s.mux.HandleFunc(kube.Core+"/{namespace}", s.cloudEndpoint)
	s.mux.HandleFunc(kube.Core+"/{namespace}/{action...}", s.cloudEndpoint)
	s.mux.HandleFunc(kube.Prefix+"/{resource}", s.cloudEndpoint)
	s.mux.HandleFunc(kube.Prefix+"/namespaces/{namespace}/{resource}", s.cloudEndpoint)
	s.mux.HandleFunc(kube.Prefix+"/namespaces/{namespace}/{resource}/{name}", s.cloudEndpoint)
	s.mux.HandleFunc(kube.Prefix+"/namespaces/{namespace}/{resource}/{name}/{action...}", s.cloudEndpoint)
	s.mux.HandleFunc("/apis/", func(w http.ResponseWriter, r *http.Request) { kube.Error(w, 404, "unknown API") })
}
func resourceError(w http.ResponseWriter, err error) {
	code := 400
	switch {
	case errors.Is(err, database.ErrNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		code = 404
	case errors.Is(err, operation.ErrConflict), errors.Is(err, operation.ErrState), errors.Is(err, database.ErrResourceConflict), errors.Is(err, agent.ErrConflict), errors.Is(err, item.ErrConflict), errors.Is(err, gorm.ErrDuplicatedKey):
		code = 409
	case errors.Is(err, item.ErrItemOwner), errors.Is(err, permission.ErrForbidden):
		code = 403
	}
	kube.Error(w, code, err.Error())
}

// Action routes share the original, authenticated handlers, including the
// streaming file responses and execution-ticket scope checks.
func (s *Server) domainRequest(w http.ResponseWriter, r *http.Request, ns, plural, name, action string) {
	prefix := "/api/workspaces"
	if ns != "" {
		prefix += "/" + url.PathEscape(ns)
	}
	if plural != "" {
		prefix += "/" + url.PathEscape(plural)
	}
	if name != "" {
		id := name
		if plural == "devices" {
			id = kube.DeviceID(name)
		}
		var err error
		if _, known := kube.Lookup(plural); known && !strings.Contains(r.Header.Get("Accept"), "application/vnd.agentuse.dto+json") && !resourceCredential(r) {
			id, err = s.resourceID(r.Context(), plural, name)
		}
		if err != nil {
			resourceError(w, err)
			return
		}
		if strings.ContainsAny(id, "/\\") || id == "." || id == ".." {
			kube.Error(w, 400, "invalid identifier")
			return
		}
		prefix += "/" + url.PathEscape(id)
	}
	if action != "" {
		// Preserve escaping in file paths and identifiers nested under a resource.
		raw := r.URL.EscapedPath()
		skip := 7
		if plural == "" {
			skip = 4
		}
		parts := strings.SplitN(strings.TrimPrefix(raw, "/"), "/", skip+1)
		if len(parts) <= skip {
			kube.Error(w, 400, "invalid subresource")
			return
		}
		prefix += "/" + parts[skip]
	}
	next := r.Clone(r.Context())
	next.URL.RawPath = prefix
	next.URL.Path, _ = url.PathUnescape(prefix)
	s.mux.ServeHTTP(w, next)
}

func (s *Server) cloudEndpoint(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept")
	ns, plural, name, action := r.PathValue("namespace"), r.PathValue("resource"), r.PathValue("name"), r.PathValue("action")
	core := plural == ""
	if ns != "" && !kube.ValidName(ns) {
		kube.Error(w, 400, "invalid namespace")
		return
	}
	if r.Method != "GET" && r.URL.Query().Has("dryRun") {
		kube.Error(w, 400, "server dry-run is unavailable")
		return
	}
	if value := r.URL.Query().Get("watch"); value != "" && value != "0" && !strings.EqualFold(value, "false") {
		kube.Error(w, 405, "watch is unavailable")
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/apply-patch") {
		kube.Error(w, 415, "use client-side apply")
		return
	}
	if core {
		if action != "" {
			if action != "routers" && !strings.HasPrefix(action, "routers/") && action != "item-definition" && !strings.HasPrefix(action, "members/") {
				kube.Error(w, 404, "unknown namespace subresource")
				return
			}
			s.domainRequest(w, r, ns, "", "", action)
			return
		}
		plural, name, ns = "namespaces", ns, ""
	} else if plural == "namespaces" {
		kube.Error(w, 404, "use /api/v1/namespaces")
		return
	}
	d, known := kube.Lookup(plural)
	if ns != "" {
		r = r.WithContext(workspace.WithID(r.Context(), ns))
		if plural == "channels" && (r.Method != "GET" || action != "") {
			s.auth(func(w http.ResponseWriter, r *http.Request) { s.channels(w, r, name, action) })(w, r)
			return
		}
		if plural == "providers" && (r.Method != "GET" || action != "") {
			s.auth(func(w http.ResponseWriter, r *http.Request) { s.providers(w, r, name, action) })(w, r)
			return
		}
		if plural == "metrics" && action == "" && (name == "query" || name == "query_range") {
			s.auth(s.metricQuery)(w, r)
			return
		}
		if !known && s.matchesItemCode(r, ns, plural) {
			plural = "items"
			d, known = kube.Lookup(plural)
		}
	}
	if !known && !(ns != "" && (plural == "views" || plural == "browser" || plural == "users" || plural == "explore")) {
		kube.Error(w, 404, "unknown resource")
		return
	}
	typed := strings.Contains(r.Header.Get("Accept"), "application/vnd.agentuse.dto+json")
	if ns != "" && plural == "nodes" && resourceCredential(r) {
		s.agentNodeRequest(w, r, d, name, action)
		return
	}
	if ns != "" && plural == "nodes" && action != "" {
		s.auth(func(w http.ResponseWriter, r *http.Request) { s.nodeAction(w, r, name, action) })(w, r)
		return
	}
	if plural == "nodes" || plural == "channels" || plural == "providers" || plural == "provideradapters" {
		typed = false
	}
	if ns != "" && (plural == "runs" && action != "" || plural == "devices" && (action == "status" || action == "harnesses")) {
		s.auth(func(w http.ResponseWriter, r *http.Request) { s.cloudAction(w, r, d, name, action) })(w, r)
		return
	}
	if typed && core && name == "" {
		s.domainRequest(w, r, "", "", "", "")
		return
	}
	if ns != "" && (typed || action != "" || !known || resourceCredential(r) || reservedAction(plural, name)) {
		s.domainRequest(w, r, ns, plural, name, action)
		return
	}
	if !core && ns == "" && r.Method != "GET" {
		kube.Error(w, 405, "namespace required")
		return
	}
	s.auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			s.writeResource(w, r, d, name)
			return
		}
		rows := []kube.Object{}
		if !core && ns == "" {
			u := currentUser(r)
			spaces, err := s.service.WorkspaceService.List(r.Context(), u.ID)
			if err != nil {
				resourceError(w, err)
				return
			}
			for _, space := range spaces {
				member := u
				member.Role = space.Role
				scoped := r.WithContext(context.WithValue(workspace.WithID(r.Context(), space.ID), userKey{}, member))
				list, e := s.resourceRows(scoped, d, "")
				if e != nil {
					resourceError(w, e)
					return
				}
				rows = append(rows, list...)
			}
		} else {
			list, e := s.resourceRows(r, d, name)
			if e != nil {
				resourceError(w, e)
				return
			}
			rows = list
		}
		if name != "" && len(rows) == 0 {
			kube.Error(w, 404, fmt.Sprintf("%s %q not found", plural, name))
			return
		}
		if name == "" {
			out := rows[:0]
			for _, row := range rows {
				if kube.Matches(row.Meta, r.URL.Query().Get("labelSelector")) {
					out = append(out, row)
				}
			}
			rows = out
		}
		writeJSON(w, 200, kube.Response(r, d, rows, name == ""))
	})(w, r)
}
func reservedAction(plural, name string) bool {
	switch plural {
	case "devices":
		return name == "latest-release" || name == "runtimes"
	case "items":
		return name == "filter-people" || name == "tags" || name == "inbox"
	case "harnesses":
		return name == "catalog"
	case "conversations":
		return name == "inbox"
	case "pages":
		return name == "render"
	case "assets":
		return name == "upload"
	}
	return false
}
func (s *Server) cloudAction(w http.ResponseWriter, r *http.Request, d kube.Resource, name, action string) {
	list, err := s.resourceRows(r, d, name)
	if err != nil {
		resourceError(w, err)
		return
	}
	if len(list) != 1 {
		kube.Error(w, 404, "resource not found")
		return
	}
	v := list[0]
	if d.Plural == "devices" && r.Method == "GET" {
		if action == "status" {
			writeJSON(w, 200, v.Status)
		} else {
			writeJSON(w, 200, v.Status["harnesses"])
		}
		return
	}
	if d.Plural == "runs" {
		conversation := v.Status["conversation_id"].(string)
		r.SetPathValue("id", conversation)
		r.SetPathValue("run_id", v.Meta.UID)
		switch r.Method + " " + action {
		case "GET log":
			run, e := s.service.RunService.GetRun(r.Context(), currentUser(r), conversation, v.Meta.UID)
			if e != nil {
				resourceError(w, e)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprint(w, run.Output)
			return
		case "GET events":
			s.handleRunEvents(w, r)
			return
		case "POST cancel":
			s.handleCancelRun(w, r)
			return
		}
		if parts := strings.Split(action, "/"); len(parts) == 3 && parts[0] == "requests" && parts[2] == "reply" && r.Method == "POST" {
			r.SetPathValue("request_id", parts[1])
			s.handleAnswerRun(w, r)
			return
		}
	}
	kube.Error(w, 405, "unsupported action")
}
