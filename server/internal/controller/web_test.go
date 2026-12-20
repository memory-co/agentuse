package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/memory-co/agentuse/server/frontend"
)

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
