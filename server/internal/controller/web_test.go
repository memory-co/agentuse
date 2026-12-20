package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/memory-co/agentuse/server/frontend"
)

func TestServeBundle(t *testing.T) {
	const script = "/assets/crepe-jXn0_a-L.js"
	const style = "/assets/crepe-b1B2c3D4.css"
	files := http.FS(fstest.MapFS{
		script[1:]:         {Data: []byte("script")},
		script[1:] + ".gz": {Data: []byte("compressed")},
		style[1:]:          {Data: []byte("style")},
		"assets/plain.js":  {Data: []byte("plain")},
		"index.html":       {Data: []byte("html")},
	})
	for _, test := range []struct{ path, accept, encoding, body string }{
		{script, "br, gzip", "gzip", "compressed"},
		{script, "", "", "script"},
		{script, "br, gzip;q=0", "", "script"},
		{style, "gzip", "", "style"},
	} {
		r := httptest.NewRequest(http.MethodGet, test.path, nil)
		r.Header.Set("Accept-Encoding", test.accept)
		w := httptest.NewRecorder()
		if !serveBundle(w, r, files) || w.Code != http.StatusOK || w.Body.String() != test.body {
			t.Fatalf("%+v: got %d %q", test, w.Code, w.Body.String())
		}
		h := w.Header()
		if h.Get("Content-Encoding") != test.encoding || h.Get("Vary") != "Accept-Encoding" ||
			!strings.Contains(h.Get("Cache-Control"), "immutable") || strings.Contains(h.Get("Content-Type"), "gzip") {
			t.Fatalf("%+v: unexpected headers %v", test, h)
		}
	}
	for _, path := range []string{"/index.html", "/assets/plain.js", "/assets/missing-a1B2c3D4.js"} {
		w := httptest.NewRecorder()
		if serveBundle(w, httptest.NewRequest(http.MethodGet, path, nil), files) || w.Header().Get("Cache-Control") != "" {
			t.Fatalf("unexpected bundle cache for %s", path)
		}
	}
}

func TestWeb(t *testing.T) {
	e := newEnv(t, Config{})
	resp, err := http.Get(e.ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if frontend.Built() {
		if resp.StatusCode != 200 || !strings.Contains(string(b), "<html") {
			t.Fatalf("built web: %d", resp.StatusCode)
		}
		return
	}
	// 没构建前端时给提示,API 照常
	if resp.StatusCode != 404 || !strings.Contains(string(b), "npm run build") {
		t.Fatalf("unbuilt web: %d %s", resp.StatusCode, b)
	}
}

func TestWorkspacePageRefresh(t *testing.T) {
	if !frontend.Built() {
		t.Skip("requires the embedded frontend build")
	}
	s := &Server{}
	for _, path := range []string{
		"/default/agent",
		"/default/model",
		"/default/asset",
		"/default/page/overview",
		"/default/agents",
		"/default/pages/overview",
		"/default/more",
		"/default/explorer/help/use",
		"/default/explorer/help/api",
		"/default/explorer/help/schema",
		"/default/explorer/help/faq",
		"/default/explorer/conversations/example?round=1",
		"/79cb9a66-90ee-4c67-b903-80b2e638a3ee/node/help/use",
		"/default/node",
		"/default/node?device_id=dev_42",
		"/default/node?node_name=worker-01",
	} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			s.handleWeb(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `id="root"`) {
				t.Fatalf("expected frontend entry, got %d", w.Code)
			}
			if w.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("expected entry to be revalidated, got %q", w.Header().Get("Cache-Control"))
			}
		})
	}
	for _, old := range []string{"/default/device", "/default/devices"} {
		if s.isWorkspaceWebRoute(httptest.NewRequest(http.MethodGet, old, nil)) {
			t.Fatal("obsolete device page", old)
		}
	}
	w := httptest.NewRecorder()
	s.handleWeb(w, httptest.NewRequest(http.MethodGet, "/assets/missing-bundle.js", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected missing asset to return 404, got %d", w.Code)
	}
}
