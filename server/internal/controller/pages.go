package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/page"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

func (s *Server) pageResult(w http.ResponseWriter, status int, v any, err error) {
	switch {
	case errors.Is(err, permission.ErrForbidden), errors.Is(err, page.ErrDenied), errors.Is(err, asset.ErrDenied):
		writeErr(w, 403, err.Error())
	case errors.Is(err, database.ErrNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		writeErr(w, 404, "页面、版本或数据源不存在")
	case errors.Is(err, database.ErrResourceConflict), errors.Is(err, file.ErrVersionConflict), errors.Is(err, gorm.ErrDuplicatedKey):
		writeErr(w, 409, "名称已占用或版本已变更")
	case errors.Is(err, router.ErrCategory), errors.Is(err, permission.ErrInvalid), errors.Is(err, page.ErrInvalid), errors.Is(err, asset.ErrInvalid), errors.Is(err, asset.ErrQuery):
		writeErr(w, 400, err.Error())
	case err != nil:
		s.log.Printf("page: %v", err)
		writeErr(w, 500, "页面操作失败")
	case status == 204:
		w.WriteHeader(status)
	default:
		writeJSON(w, status, v)
	}
}

func (s *Server) handlePages(w http.ResponseWriter, r *http.Request) {
	ctx, name := r.Context(), r.PathValue("name")
	u, run, ok := s.pageCaller(w, r)
	if !ok {
		return
	}
	svc := s.service.PageService
	switch r.Method {
	case "GET":
		if name == "" {
			if run != nil {
				rows, err := svc.ListForRun(ctx, u, *run)
				s.pageResult(w, 200, rows, err)
				return
			}
			filters, ok := readFilterGroups[sdk.PageFilterGroups](w, r)
			if !ok {
				return
			}
			rows, err := svc.List(ctx, u, "", filters)
			s.pageResult(w, 200, rows, err)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/pages/"+name) {
			item, err := svc.Get(ctx, u, name)
			s.pageResult(w, 200, item, err)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/versions") {
			rows, err := svc.Versions(ctx, u, name)
			s.pageResult(w, 200, rows, err)
			return
		}
		v, err := pageNumber(r, "version")
		if err != nil {
			s.pageResult(w, 400, nil, err)
			return
		}
		src, err := svc.Source(ctx, u, name, v, true)
		s.pageResult(w, 200, src, err)
	case "DELETE":
		_, err := svc.Change(ctx, u, name, sdk.PageRevision{}, true)
		s.pageResult(w, 204, nil, err)
	case "POST", "PUT":
		if name != "" && r.Method == "POST" {
			var revision sdk.PageRevision
			if readMessageJSON(r, &revision) != nil {
				writeErr(w, 400, "invalid revision")
				return
			}
			p, err := svc.Change(ctx, u, name, revision, false)
			s.pageResult(w, 200, p, err)
			return
		}
		var in sdk.PageInput
		if readMessageJSON(r, &in) != nil || name != "" && (in.Name != name || in.BaseVersion <= 0) || name == "" && in.BaseVersion != 0 {
			writeErr(w, 400, "invalid page")
			return
		}
		var p sdk.Page
		var err error
		if run != nil {
			p, err = svc.SaveForRun(ctx, u, in, *run)
		} else {
			p, err = svc.Save(ctx, u, in, nil)
		}
		status := 200
		if name == "" {
			status = 201
		}
		s.pageResult(w, status, p, err)
	}
}

func (s *Server) handleDataQuery(w http.ResponseWriter, r *http.Request) {
	var q sdk.DataQuery
	if readMessageJSON(r, &q) != nil {
		writeErr(w, 400, "invalid query")
		return
	}
	id := r.PathValue("id")
	if strings.HasSuffix(r.URL.Path, "/test") {
		a, err := s.service.AssetService.Get(r.Context(), currentUser(r), id)
		if err != nil {
			s.pageResult(w, 200, nil, err)
			return
		}
		q = sdk.DataQuery{Version: a.CurrentVersion, Query: "vector(1)"}
		if a.Kind == "database" {
			q.Query = "SELECT 1"
		}
	}
	frames, err := s.service.AssetService.Query(r.Context(), currentUser(r), sdk.AssetRef{AssetID: id, AssetVersion: q.Version}, q, true)
	s.pageResult(w, 200, frames, err)
}

func pageNumber(r *http.Request, key string) (int64, error) {
	q := r.URL.Query()
	if !q.Has(key) {
		return 0, nil
	}
	n, err := strconv.ParseInt(q.Get(key), 10, 64)
	if err != nil || n < 0 {
		return 0, page.ErrInvalid
	}
	return n, nil
}

func (s *Server) handleRender(w http.ResponseWriter, r *http.Request) {
	var req sdk.RenderRequest
	ctx := r.Context()
	format := r.URL.Query().Get("format")
	if r.Method == "POST" {
		if readMessageJSON(r, &req) != nil {
			writeErr(w, 400, "invalid page request")
			return
		}
	} else {
		req.Name = r.PathValue("name")
		q := r.URL.Query()
		var width int64
		for key, dst := range map[string]*int64{"width": &width, "version": &req.Version, "from": &req.From, "to": &req.To} {
			n, err := pageNumber(r, key)
			if err != nil {
				s.pageResult(w, 400, nil, err)
				return
			}
			*dst = n
		}
		req.Width = int(width)
		req.Params = map[string]string{}
		for key := range q {
			if strings.HasPrefix(key, "var-") {
				req.Params[key[4:]] = q.Get(key)
			}
		}
	}
	switch format {
	case "", "json", "png", "svg", "pdf":
	default:
		writeErr(w, 400, "invalid export format")
		return
	}
	if req.Width != 0 && (req.Width < 320 || req.Width > 2400) || req.Version < 0 {
		writeErr(w, 400, "invalid export width or version")
		return
	}
	u, run, ok := s.pageCaller(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var out sdk.PageRender
	var err error
	if run != nil {
		out, err = s.service.PageService.RenderForRun(ctx, u, req, *run)
	} else {
		out, err = s.service.PageService.Render(ctx, u, req, nil)
	}
	if err != nil || format == "" || format == "json" {
		s.pageResult(w, 200, out, err)
		return
	}
	data, err := page.Export(ctx, out.Root, req.Width, format)
	if err != nil {
		s.pageResult(w, 200, nil, err)
		return
	}
	w.Header().Set("Content-Type", map[string]string{"svg": "image/svg+xml", "png": "image/png", "pdf": "application/pdf"}[format])
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", "attachment; filename=page."+format)
	w.Write(data)
}

// Run credentials never inherit the conversation owner's administrative role.
// Only list, create, save source and temporary render accept this credential.
func (s *Server) pageCaller(w http.ResponseWriter, r *http.Request) (sdk.User, *page.Execution, bool) {
	p := currentExecution(r)
	if p == nil {
		return currentUser(r), nil, true
	}
	ctx := r.Context()
	if p.RunID == "" || r.Header.Get("X-Agentuse-Run") != p.RunID {
		writeErr(w, 403, "active run required")
		return sdk.User{}, nil, false
	}
	if _, err := s.service.WorkspaceService.Role(ctx, workspace.ID(ctx), p.UserID); err != nil {
		writeErr(w, 403, "membership required")
		return sdk.User{}, nil, false
	}
	run := &page.Execution{ConversationID: p.Claims.ConversationID, RunID: p.RunID}
	if r.Method != "GET" {
		v, err := s.service.AgentService.ReadVersion(ctx, s.service.DB, p.Claims.AgentVersionID)
		if err != nil {
			s.pageResult(w, 200, nil, err)
			return sdk.User{}, nil, false
		}
		run.Assets = v.Assets
	}
	return currentUser(r), run, true
}
