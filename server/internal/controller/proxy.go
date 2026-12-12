package controller

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/sdk/golang"
	deviceproxy "github.com/memory-co/agentuse/server/internal/proxy"
)

const proxyDashboard = "/api/workspaces/{workspace_id}/devices/proxy"

func (s *Server) handleProxyData(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Proxy == nil {
		http.NotFound(w, r)
		return
	}
	s.cfg.Proxy.ServeData(w, r)
}

// A workspace admin can manage membership, but cannot act as a device
// owner to expose or browse a private service on their computer.
func (s *Server) proxyActor(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get(actAsHeader) != "" {
		actor, err := s.requestUser(r)
		if err != nil || actor.ID != currentUser(r).ID {
			writeErr(w, http.StatusForbidden, "device previews do not allow impersonation")
			return false
		}
	}
	return true
}

func (s *Server) proxyRequest(w http.ResponseWriter, r *http.Request) bool {
	if !s.proxyActor(w, r) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	if s.cfg.Proxy == nil {
		writeErr(w, http.StatusNotFound, "device previews are disabled")
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != s.cfg.Proxy.MainOrigin(r) {
		writeErr(w, http.StatusForbidden, "invalid preview request origin")
		return false
	}
	return true
}

func proxyError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, deviceproxy.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, deviceproxy.ErrDenied):
		status = http.StatusForbidden
	case errors.Is(err, deviceproxy.ErrOffline):
		status = http.StatusConflict
	case errors.Is(err, deviceproxy.ErrCapacity):
		status = http.StatusTooManyRequests
	}
	writeErr(w, status, err.Error())
}

func (s *Server) handleProxyForwards(w http.ResponseWriter, r *http.Request) {
	if !s.proxyRequest(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Proxy.List(workspace.ID(r.Context()), currentUser(r).ID))
}

func (s *Server) handleSavePreview(w http.ResponseWriter, r *http.Request) {
	if !s.proxyRequest(w, r) {
		return
	}
	var request deviceproxy.SavePreview
	if err := readMessageJSON(r, &request); err != nil {
		proxyError(w, err)
		return
	}
	model, err := s.cfg.Proxy.Save(r.Context(), currentUser(r).ID, request)
	if err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model)
}

func (s *Server) handleRemovePreview(w http.ResponseWriter, r *http.Request) {
	if !s.proxyRequest(w, r) {
		return
	}
	if err := s.cfg.Proxy.Remove(workspace.ID(r.Context()), currentUser(r).ID, r.PathValue("id")); err != nil {
		proxyError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleOpenPreview(w http.ResponseWriter, r *http.Request) {
	if !s.proxyRequest(w, r) {
		return
	}
	launch, err := s.cfg.Proxy.Open(workspace.ID(r.Context()), currentUser(r).ID, r.PathValue("id"))
	if err != nil {
		proxyError(w, err)
		return
	}
	if launch.Managed {
		if err := s.service.DeviceService.RecordPortPreview(r.Context(), currentUser(r), r.PathValue("id")); err != nil {
			s.serviceErr(w, err)
			return
		}
	}
	s.cfg.Proxy.RenderLaunch(w, launch)
}

var proxyPage = template.Must(template.New("proxy").Funcs(template.FuncMap{"roles": func() []string { return []string{"viewer", "user", "editor"} }}).Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Device previews</title>
<style>
body { color-scheme:light dark; font: 16px system-ui; margin: 3rem auto; max-width: 58rem; padding: 0 1rem }
h1 { font-size:1.6rem } article {border:1px solid GrayText;border-radius:.75rem;padding:1rem;margin:.75rem 0}
h2 {margin:0 0 .5rem;font-size:1.1rem} form {display:inline-flex;align-items:center;gap:.5rem;margin:.25rem .5rem .25rem 0}
button,select {font:inherit;padding:.35rem .65rem}
</style></head><body><h1>Device previews</h1>
{{range .Forwards}}<article><h2>{{.Name}}</h2><p><code>{{.DeviceID}}</code> · {{if .Online}}Online{{else}}Offline{{end}}</p>
{{if and .Online .Preview .Preview.URL}}
<form method="post" action="{{$.Path}}/previews/{{.Preview.ID}}/open"><button type="submit">Open preview</button></form>
{{end}}
{{if and .Owner (not .Managed)}}
<form method="post"><input type="hidden" name="device_id" value="{{.DeviceID}}"><input type="hidden" name="name" value="{{.Name}}">
<label>Namespace members <select name="namespace_role">{{if .Preview}}{{template "roles" .Preview.NamespaceRole}}{{else}}{{template "roles" ""}}{{end}}</select></label>
{{if .Preview}}{{range .Preview.Access}}{{if eq .Subject.Kind "User"}}
<label>{{.Subject.Name}} <input type="hidden" name="user" value="{{.Subject.Name}}"><select name="role">{{template "roles" .Role}}</select></label>{{end}}{{end}}{{end}}
<label><input name="user" placeholder="Member ID"><select name="role">{{template "roles" ""}}</select></label>
<button type="submit" name="action" value="save">{{if .Preview}}Save{{else}}Enable preview{{end}}</button></form>
{{if .Preview}}
<form method="post"><input type="hidden" name="id" value="{{.Preview.ID}}"><button type="submit" name="action" value="remove">Close preview</button></form>
{{end}}{{end}}
</article>{{else}}<p>No device forwards are available.</p>{{end}}
</body></html>{{define "roles"}}<option value="">No access</option>{{range $role := roles}}<option value="{{$role}}" {{if eq $role $}}selected{{end}}>{{$role}}</option>{{end}}{{end}}`))

func (s *Server) handleProxyDashboard(w http.ResponseWriter, r *http.Request) {
	if !s.proxyRequest(w, r) {
		return
	}
	proxy := s.cfg.Proxy
	workspaceID, user := workspace.ID(r.Context()), currentUser(r).ID
	path := "/api/workspaces/" + url.PathEscape(workspaceID) + "/devices/proxy"
	if r.Method == http.MethodPost {
		if r.Header.Get("Origin") != proxy.MainOrigin(r) {
			writeErr(w, http.StatusForbidden, "invalid preview request origin")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 131072)
		if err := r.ParseForm(); err != nil {
			proxyError(w, err)
			return
		}
		for field := range r.PostForm {
			switch field {
			case "action", "device_id", "name", "namespace_role", "user", "role", "id":
			default:
				writeErr(w, http.StatusBadRequest, "unknown preview field")
				return
			}
		}
		var err error
		switch r.PostForm.Get("action") {
		case "save":
			if !r.PostForm.Has("namespace_role") {
				writeErr(w, http.StatusBadRequest, "namespace_role is required")
				return
			}
			access := []agentuse.AccessGrant{}
			if role := r.PostForm.Get("namespace_role"); role != "" {
				access = append(access, agentuse.AccessGrant{Subject: agentuse.AccessSubject{Kind: "NamespaceMembers"}, Role: role})
			}
			names, roles := r.PostForm["user"], r.PostForm["role"]
			if len(names) != len(roles) {
				proxyError(w, errors.New("invalid access"))
				return
			}
			for i, name := range names {
				if roles[i] != "" {
					access = append(access, agentuse.AccessGrant{Subject: agentuse.AccessSubject{Kind: "User", Name: name}, Role: roles[i]})
				}
			}
			_, err = proxy.Save(r.Context(), user, deviceproxy.SavePreview{DeviceID: r.PostForm.Get("device_id"), Name: r.PostForm.Get("name"), Access: access})
		case "remove":
			err = proxy.Remove(workspaceID, user, r.PostForm.Get("id"))
		default:
			err = errors.New("unknown preview action")
		}
		if err != nil {
			proxyError(w, err)
			return
		}
		http.Redirect(w, r, path, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	_ = proxyPage.Execute(w, struct {
		Path     string
		Forwards []deviceproxy.Forward
	}{path, proxy.List(workspaceID, user)})
}
