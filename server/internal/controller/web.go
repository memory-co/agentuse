package controller

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/memory-co/agentuse/server/frontend"
)

var webFiles = http.FS(frontend.FS())
var static = http.FileServer(webFiles)

// Vite changes these URLs when the contents change. Never cache the HTML
// entry point or a missing bundle under the same policy.
var webBundle = regexp.MustCompile(`^/assets/[\w.-]+-[\w-]{8}\.(m?js|css)$`)

func serveBundle(w http.ResponseWriter, r *http.Request, files http.FileSystem) bool {
	name := r.URL.Path
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !webBundle.MatchString(name) {
		return false
	}
	file, err := files.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Add("Vary", "Accept-Encoding")
	if r.Header.Get("Range") == "" && httpguts.HeaderValuesContainsToken(r.Header.Values("Accept-Encoding"), "gzip") {
		if compressed, err := files.Open(name + ".gz"); err == nil {
			defer compressed.Close()
			file = compressed
			w.Header().Set("Content-Encoding", "gzip")
		}
	}
	http.ServeContent(w, r, name, time.Time{}, file)
	return true
}

// Keep the SPA fallback on workspace routes so missing bundles and other
// resources still return a normal 404.
var workspaceWebRoute = regexp.MustCompile(`^/([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(/?$|/(explorer?|conversations|items?|issues?|agents?|node|models?|assets?|pages?|more|settings|users|harnesses|upgrades)(/|$))`)
var workspaceWebPrefix = regexp.MustCompile(`^/([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)/`)

func (s *Server) isWorkspaceWebRoute(r *http.Request) bool {
	if workspaceWebRoute.MatchString(r.URL.Path) {
		return true
	}
	prefix := workspaceWebPrefix.FindString(r.URL.Path)
	if prefix == "" {
		return false
	}
	code, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if s.service == nil {
		return false
	}
	_, ok := s.service.RouterService.Resolve(r.Context(), strings.Trim(prefix, "/"), code)
	return ok
}

// handleWeb 托管 frontend/dist 里的网页。没构建前端时给一句提示,API 不受影响。
func (s *Server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if !frontend.Built() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("网页还没构建:cd frontend && npm ci && npm run build,然后重新编译 agentuse-server(或直接 make build)。\n"))
		return
	}
	if serveBundle(w, r, webFiles) {
		return
	}
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && s.isWorkspaceWebRoute(r) {
		w.Header().Set("Cache-Control", "no-cache")
		r = r.Clone(r.Context())
		r.URL.Path = "/"
		r.URL.RawPath = ""
	}
	static.ServeHTTP(w, r)
}
