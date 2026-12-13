package proxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service"
	"github.com/memory-co/agentuse/server/internal/service/workspace"
)

func TestFetchBridgeRoute(t *testing.T) {
	const path = "/proxy/1234567890abcdef1234567890abcdef/"
	s := &Server{}
	for _, tc := range []struct {
		method, suffix string
		status         int
	}{
		{"GET", "_agentuse_preview/app", 200},
		{"POST", "_agentuse_preview/app", 404},
		{"GET", "_agentuse_preview/other", 404},
		{"GET", "", 401},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, path+tc.suffix, nil)
		if !s.ServePreview(w, r) || w.Code != tc.status {
			t.Fatalf("%s %s: got %d, want %d", tc.method, tc.suffix, w.Code, tc.status)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path+"?health=1", nil)
	r.Header.Set("Origin", "null")
	if !s.ServePreview(w, r) || w.Code != http.StatusForbidden {
		t.Fatal("opaque requests must still be rejected")
	}
}

func TestBrowserBridge(t *testing.T) {
	py := os.Getenv("BRIDGE_PYTHON")
	if py == "" {
		t.Skip("set BRIDGE_PYTHON to a Python with Playwright")
	}
	db, err := gorm.Open(gormlite.Open(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	sql.SetMaxOpenConns(1)
	m := models.WorkspaceMember{WorkspaceID: "default", UserID: "owner", Role: "owner"}
	if err = db.AutoMigrate(&m); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	s, err := New(t.Context(), Config{WindowMiB: 4, MaxStreams: 16}, &service.Service{WorkspaceService: &workspace.Service{DB: db}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const id = "1234567890abcdef1234567890abcdef"
	k := deviceKey{"default", "device", true}
	s.previews[id] = &previewEntry{ctx: t.Context(), owner: "owner", key: forwardKey{k, "app"}}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("preview cookie reached app")
		}
		switch {
		case r.Method == "GET" && r.URL.RawQuery == "":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><body><script>
                fetch("?health=1").then(r=>r.json()).then(d=>document.body.dataset.ready=d.ok)
            </script></body>`)
		case r.URL.RawQuery == "health=1":
			io.WriteString(w, `{"ok":true}`)
		case r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"input":42}` || r.Header.Get("Content-Type") != "application/json" {
				t.Error("bad request payload")
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"job":7}`)
		case r.URL.RawQuery == "job=7":
			io.WriteString(w, `{"answer":42}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer app.Close()
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", app.Listener.Addr().String())
	}}
	defer tr.CloseIdleConnections()
	s.tunnels[k] = &deviceTunnel{owner: "owner", targets: map[string]*tunnelTarget{"app": {transport: tr, lifetime: &targetLifetime{ctx: t.Context()}}}}
	s.previews[id].info.URL = s.previewPath(id)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/launch" {
			launch, err := s.Open("default", "owner", id)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			launch.FetchBridge = r.URL.Query().Get("view") == "fetch"
			s.RenderLaunch(w, launch)
			return
		}
		if !s.ServePreview(w, r) {
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	cmd := exec.CommandContext(t.Context(), py, "browser_test.py", ts.URL+s.previewPath(id))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
