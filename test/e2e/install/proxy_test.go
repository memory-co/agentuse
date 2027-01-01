package install

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"gopkg.in/yaml.v3"

	"github.com/memory-co/agentuse/internal/clientprofile"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

const previewMainOrigin = "https://agentuse.example.test"
const previewDashboardPath = "/api/workspaces/default/devices/proxy"

var previewToken = regexp.MustCompile(`管理员 API 令牌\(只显示这一次\): (ut_[0-9a-f]+)`)
var previewTicket = regexp.MustCompile(`name="ticket" value="([0-9a-f]{64})"`)

func TestDeviceProxy(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	bin := e2eutil.Binary(t, "agentuse")
	proxyBin := e2eutil.Binary(t, "agentuse-proxy")
	address, token := startPreviewServer(t, bin)
	api := sdk.New(address, token)
	member, err := api.CreateUser(ctx, sdk.CreateUserRequest{Name: "Proxy member", Email: "preview-member@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	device, err := api.CreateDevice(ctx, "", "Preview device")
	if err != nil {
		t.Fatal(err)
	}
	profilePath := registerPreviewDevice(t, ctx, address, device)
	profile, err := clientprofile.Read(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := profile.Credentials()
	if err != nil {
		t.Fatal(err)
	}
	control, auth, err := securews.Authenticate(ctx, address, credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	id := auth.DeviceID
	controlHeartbeat := func(id string) {
		t.Helper()
		if err := control.Write(ctx, protocol.Message{Type: protocol.TypeHeartbeat, ID: id, FreeSessions: 1}); err != nil {
			t.Fatal(err)
		}
		var ack protocol.Message
		if err := control.Read(ctx, &ack); err != nil || ack.ID != id || ack.Status != protocol.AckOK {
			t.Fatal("execution heartbeat failed during proxy test", err)
		}
	}
	controlHeartbeat("before-proxy")
	bulkStarted := make(chan struct{}, 4)
	finishBulk := make(chan struct{})
	finish := sync.OnceFunc(func() { close(finishBulk) })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /bulk", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "begin")
		w.(http.Flusher).Flush()
		select {
		case bulkStarted <- struct{}{}:
		case <-r.Context().Done():
			return
		}
		select {
		case <-finishBulk:
			_, _ = io.WriteString(w, " done")
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-AgentUse-User") != "" || strings.Contains(r.Header.Get("Cookie"), "agentuse-preview") ||
			strings.Contains(r.Header.Get("Cookie"), "agentuse_token") {
			t.Error("platform credentials reached the device port")
		}
		http.SetCookie(w, &http.Cookie{Name: "app", Value: "allowed", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "another-preview", Value: "denied", Path: "/", Domain: "preview.example.net"})
		http.SetCookie(w, &http.Cookie{Name: "__Host-agentuse-preview", Value: "denied", Path: "/"})
		fmt.Fprint(w, "device preview ", r.URL.RequestURI())
	})
	mux.HandleFunc("GET /socket", func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		for {
			typ, body, err := ws.Read(r.Context())
			if err != nil || ws.Write(r.Context(), typ, body) != nil {
				return
			}
		}
	})
	upstream := httptest.NewServer(mux)
	defer func() { finish(); upstream.Close() }()
	docsUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "docs preview ", r.URL.RequestURI())
	}))
	defer docsUpstream.Close()
	replacement := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "replacement docs ", r.URL.RequestURI())
	}))
	defer replacement.Close()
	configPath := filepath.Join(t.TempDir(), "proxy.yaml")
	webPort, err := strconv.Atoi(strings.TrimPrefix(upstream.URL, "http://127.0.0.1:"))
	if err != nil {
		t.Fatal(err)
	}
	docsAddress := strings.TrimPrefix(docsUpstream.URL, "http://")
	writeConfig := func(forwards map[string]any) {
		t.Helper()
		raw, err := yaml.Marshal(map[string]any{"profile": profilePath, "forwards": forwards})
		if err != nil {
			t.Fatal(err)
		}
		next := configPath + ".next"
		if err = os.WriteFile(next, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.Rename(next, configPath); err != nil {
			t.Fatal(err)
		}
	}
	initialForwards := map[string]any{"web": webPort, "docs": docsAddress}
	writeConfig(initialForwards)
	startProxy := func() *e2eutil.Proc {
		return e2eutil.Start(t, exec.Command(proxyBin, "--config", configPath))
	}

	worker := startProxy()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	request := func(method, path, host, bearer, origin, contentType string, body io.Reader, cookies ...*http.Cookie) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, address+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
			req.Header.Set("X-AgentUse-User", bearer)
		}
		// Impersonation is a platform operation. Test stripping on preview hosts only.
		if host == "" {
			req.Header.Del("X-AgentUse-User")
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, string(raw)
	}
	waitOnline := func(want ...string) {
		e2eutil.WaitFor(t, 12*time.Second, "proxy forward state", func() bool {
			resp, body := request("GET", previewDashboardPath+"/forwards", "", token, "", "", nil)
			if resp.StatusCode != 200 {
				return false
			}
			var forwards []struct {
				Name   string `json:"name"`
				Online bool   `json:"online"`
			}
			if err := json.Unmarshal([]byte(body), &forwards); err != nil {
				t.Fatal(err)
			}
			var online []string
			for _, forward := range forwards {
				if forward.Online {
					online = append(online, forward.Name)
				}
			}
			slices.Sort(online)
			return slices.Equal(online, want)
		})
	}
	assertStatus := func(resp *http.Response, want int, body string) {
		t.Helper()
		if resp.StatusCode != want {
			t.Fatalf("status %d, want %d: %s", resp.StatusCode, want, body)
		}
	}
	waitOnline("docs", "web")
	save := func(name string, access []sdk.AccessGrant, want int) string {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"device_id": id, "name": name, "access": access})
		resp, body := request("POST", previewDashboardPath+"/previews", "", token, "", "application/json", bytes.NewReader(raw))
		assertStatus(resp, want, body)
		var preview struct {
			ID string `json:"id"`
		}
		if want == 200 {
			if err = json.Unmarshal([]byte(body), &preview); err != nil {
				t.Fatal(err)
			}
		}
		return preview.ID
	}
	save("undeclared", []sdk.AccessGrant{}, 409)
	pid := save("web", []sdk.AccessGrant{}, 200)
	host := pid + ".preview.example.net"
	path := previewDashboardPath + "/previews/" + pid
	docsID := save("docs", []sdk.AccessGrant{}, 200)
	if docsID == pid {
		t.Fatal("two named ports were assigned the same preview")
	}
	docsHost := docsID + ".preview.example.net"
	open := func(path, token string, want int) string {
		t.Helper()
		resp, body := request("POST", path+"/open", "", token, previewMainOrigin, "", nil)
		assertStatus(resp, want, body)
		if want != 200 {
			return ""
		}
		match := previewTicket.FindStringSubmatch(body)
		if match == nil {
			t.Fatal("missing one-time preview ticket")
		}
		return match[1]
	}
	exchange := func(host, ticket string, want int) *http.Cookie {
		t.Helper()
		form := url.Values{"ticket": {ticket}}
		resp, body := request("POST", "/_agentuse_preview/session", host, "", previewMainOrigin, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
		assertStatus(resp, want, body)
		if want != 303 {
			return nil
		}
		cookies := resp.Cookies()
		if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Domain != "" {
			t.Fatal("preview session cookie must be secure and host-only")
		}
		return cookies[0]
	}
	open(path, member.Token, 403)
	ticket := open(path, token, 200)
	ownerCookie := exchange(host, ticket, 303)
	exchange(host, ticket, 403)
	docsTicket := open(previewDashboardPath+"/previews/"+docsID, token, 200)
	exchange(host, docsTicket, 403)
	docsCookie := exchange(docsHost, docsTicket, 303)
	resp, body := request("GET", "/app/asset?q=1", host, "debug", "", "", nil, ownerCookie, &http.Cookie{Name: "agentuse_token", Value: "private"})
	assertStatus(resp, 200, body)
	if body != "device preview /app/asset?q=1" || len(resp.Cookies()) != 1 || resp.Cookies()[0].Name != "app" {
		t.Fatal("proxy did not preserve application path, query and only its host cookie", body)
	}
	resp, body = request("GET", "/", docsHost, "", "", "", nil, ownerCookie)
	assertStatus(resp, 403, body)
	checkDocs := func(path string) {
		t.Helper()
		resp, body := request("GET", path, docsHost, "", "", "", nil, docsCookie)
		assertStatus(resp, 200, body)
		if body != "docs preview "+path {
			t.Fatalf("docs preview reached the wrong local port: %q", body)
		}
	}
	checkDocs("/")
	bulkResult := make(chan error, 4)
	for range 4 {
		go func() {
			req, err := http.NewRequestWithContext(ctx, "GET", address+"/bulk", nil)
			if err != nil {
				bulkResult <- err
				return
			}
			req.Host = host
			req.AddCookie(ownerCookie)
			response, err := client.Do(req)
			if err != nil {
				bulkResult <- err
				return
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err == nil && (response.StatusCode != 200 || string(body) != "begin done") {
				err = fmt.Errorf("unexpected streamed response %d", response.StatusCode)
			}
			bulkResult <- err
		}()
	}
	for range 4 {
		select {
		case <-bulkStarted:
		case err := <-bulkResult:
			t.Fatal("stream ended before flush", err)
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent streams did not reach the device")
		}
	}
	resp, body = request("GET", "/during-download", host, "", "", "", nil, ownerCookie)
	assertStatus(resp, 200, body)
	checkDocs("/during-download")
	controlHeartbeat("during-proxy")
	finish()
	for range 4 {
		if err := <-bulkResult; err != nil {
			t.Fatal(err)
		}
	}
	resp, body = request("GET", "/", host, "", "https://other.preview.example.net", "", nil, ownerCookie)
	assertStatus(resp, 403, body)
	resp, body = request("GET", "/api/me", host, token, "", "", nil)
	assertStatus(resp, 401, body)

	dial := &http.Transport{DialContext: func(ctx context.Context, netw, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, netw, strings.TrimPrefix(address, "http://"))
	}}
	defer dial.CloseIdleConnections()
	ws, _, err := websocket.Dial(ctx, "ws://"+host+"/socket", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: dial},
		HTTPHeader: http.Header{"Origin": {"https://" + host}, "Cookie": {ownerCookie.Name + "=" + ownerCookie.Value}},
	})
	if err != nil {
		t.Fatal("preview WebSocket upgrade", err)
	}
	defer ws.CloseNow()
	checkWebSocket := func(value string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := ws.Write(ctx, websocket.MessageText, []byte(value)); err != nil {
			t.Fatal(err)
		}
		_, message, err := ws.Read(ctx)
		if err != nil || string(message) != value {
			t.Fatal("existing preview WebSocket was interrupted", err)
		}
	}
	checkWebSocket("before reload")
	writeConfig(map[string]any{"web": webPort, "docs": "192.0.2.5:4000", "status": docsAddress})
	e2eutil.WaitFor(t, 5*time.Second, "invalid proxy configuration reported", func() bool {
		return strings.Contains(worker.Output(), "keeping the last valid proxy configuration")
	})
	waitOnline("docs", "web")
	checkDocs("/after-invalid-config")
	checkWebSocket("after invalid reload")

	writeConfig(map[string]any{"web": webPort, "docs": strings.TrimPrefix(replacement.URL, "http://"), "status": docsAddress})
	waitOnline("docs", "status", "web")
	e2eutil.WaitFor(t, 5*time.Second, "changed port reached by same preview", func() bool {
		response, body := request("GET", "/new-port", docsHost, "", "", "", nil, docsCookie)
		return response.StatusCode == 200 && body == "replacement docs /new-port"
	})
	statusID := save("status", []sdk.AccessGrant{}, 200)
	statusHost := statusID + ".preview.example.net"
	statusCookie := exchange(statusHost, open(previewDashboardPath+"/previews/"+statusID, token, 200), 303)
	resp, body = request("GET", "/new-forward", statusHost, "", "", "", nil, statusCookie)
	assertStatus(resp, 200, body)
	if body != "docs preview /new-forward" {
		t.Fatal("added port reached wrong target", body)
	}
	checkWebSocket("after changed and added forwards")

	writeConfig(map[string]any{"web": webPort})
	waitOnline("web")
	resp, body = request("GET", "/", docsHost, "", "", "", nil, docsCookie)
	assertStatus(resp, 502, body)
	checkWebSocket("after removed forward")
	writeConfig(initialForwards)
	waitOnline("docs", "web")
	checkDocs("/after-restoring-port")
	checkWebSocket("after restored forward")
	ws.CloseNow()

	writeConfig(map[string]any{})
	waitOnline()
	writeConfig(initialForwards)
	waitOnline("docs", "web")
	checkDocs("/after-empty-forward-list")
	if strings.Count(worker.Output(), "connected to ") != 1 {
		t.Fatal("hot reload reconnected the device data channel")
	}

	if updated := save("web", []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: "NamespaceMembers"}, Role: "user"}}, 200); updated != pid {
		t.Fatal("sharing changed preview id")
	}
	memberCookie := exchange(host, open(path, member.Token, 200), 303)
	resp, body = request("GET", "/", host, "", "", "", nil, memberCookie)
	assertStatus(resp, 200, body)
	save("web", []sdk.AccessGrant{}, 200)
	resp, body = request("GET", "/", host, "", "", "", nil, memberCookie)
	assertStatus(resp, 403, body)
	worker.Stop()
	waitOnline()
	resp, body = request("GET", "/", host, "", "", "", nil, ownerCookie)
	assertStatus(resp, 502, body)
	worker = startProxy()
	waitOnline("docs", "web")
	resp, body = request("GET", "/", host, "", "", "", nil, ownerCookie)
	assertStatus(resp, 200, body)
	resp, body = request("DELETE", path, "", token, "", "", nil)
	assertStatus(resp, 204, body)
	resp, body = request("GET", "/", host, "", "", "", nil, ownerCookie)
	assertStatus(resp, 403, body)
	checkDocs("/after-web-closed")
	if _, err = api.ResetDevice(ctx, "", id); err != nil {
		t.Fatal(err)
	}
	waitOnline()
	worker.Stop()
}

func startPreviewServer(t *testing.T, bin string) (string, string) {
	return startPortServer(t, bin, "--public-url", previewMainOrigin, "--proxy-preview-domain", "preview.example.net")
}

func startPortServer(t *testing.T, bin string, flags ...string) (string, string) {
	t.Helper()
	local, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := local.Addr().String()
	local.Close()
	home := t.TempDir()
	e2eutil.ControlPlaneOnly(t, home)
	cmd := exec.Command(bin, append([]string{"start", "--addr", address, "--admin-email", "admin@example.test", "--db", filepath.Join(home, "proxy.db")}, flags...)...)
	cmd.Env = e2eutil.Env(home)
	p := e2eutil.Start(t, cmd)
	var token string
	e2eutil.WaitFor(t, 15*time.Second, "preview server startup", func() bool {
		out := p.Output()
		found := previewToken.FindStringSubmatch(out)
		if len(found) == 2 && strings.Contains(out, "服务已启动") {
			token = found[1]
			return true
		}
		return false
	})
	return "http://" + address, token
}

func registerPreviewDevice(t *testing.T, ctx context.Context, address string, device *sdk.Device) string {
	t.Helper()
	home := t.TempDir()
	config := filepath.Join(home, "profiles")
	cmd := exec.CommandContext(ctx, e2eutil.Binary(t, "agentuse"), "client", "register", "--config", config,
		"--server", address, "--server-pin", device.SetupServerPin)
	cmd.Env = e2eutil.Env(home)
	cmd.Stdin = strings.NewReader(device.SetupToken + "\n")
	e2eutil.MustRun(t, cmd)
	paths, err := filepath.Glob(filepath.Join(home, "profiles", "*.yaml"))
	if err != nil || len(paths) != 1 {
		t.Fatal("could not locate registered device credentials", err)
	}
	return paths[0]
}
