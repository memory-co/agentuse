package session

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

func TestClientMultiEndpointFilesAndUI(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cli := e2eutil.Binary(t, "agentuse")
	fake := e2eutil.Binary(t, "fakeharness")
	home := t.TempDir()
	cfg := filepath.Join(home, ".agentuse", "profiles")
	os.MkdirAll(filepath.Dir(cfg), 0700)
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{"claude": map[string]any{"disabled": true}, "codex": map[string]any{"disabled": true}, "fake": map[string]any{"command": fake}}})
	type platform struct {
		c        *agentuse.Client
		device   *agentuse.Device
		endpoint string
	}
	platforms := []platform{}
	for i := 0; i < 2; i++ {
		server := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse"), t.TempDir())
		c := agentuse.New(server.URL, server.AdminToken)
		publishTestHarnesses(t, cfg, c)
		e2eutil.MustCreateUser(t, ctx, c, "client-user")
		d, e := c.CreateDevice(ctx, "client-user", "client machine")
		if e != nil {
			t.Fatal(e)
		}
		name := []string{"work", "personal"}[i]
		if err := os.MkdirAll(cfg, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg, name+".yaml"), []byte("server: "+server.URL+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(cli, "client", "register", "--profile", name, "--server-pin", d.SetupServerPin, "--config", cfg)
		cmd.Stdin = strings.NewReader(d.SetupToken)
		cmd.Env = e2eutil.Env(home)
		e2eutil.MustRun(t, cmd)
		u, _ := url.Parse(server.URL)
		platforms = append(platforms, platform{c, d, "http---" + strings.ReplaceAll(u.Host, ":", "%3A")})
	}
	list := exec.Command(cli, "client", "profile", "list", "--config", cfg)
	list.Env = e2eutil.Env(home)
	out := string(e2eutil.MustRun(t, list))
	if !strings.Contains(out, "work") || !strings.Contains(out, "personal") || strings.Contains(out, "device.json") {
		t.Fatal("profile list", out)
	}
	for _, name := range []string{"work", "personal"} {
		b, e := os.ReadFile(filepath.Join(cfg, name+".yaml"))
		if !strings.Contains(string(b), "client-key-data:") || strings.Contains(string(b), "enabled:") {
			t.Fatal("unexpected profile format", name)
		}
		if e != nil || strings.Contains(string(b), "endpoint_id:") || strings.Contains(string(b), "\n    id:") {
			t.Fatal("derived ID persisted in YAML", e)
		}
	}
	cmd := exec.Command(cli, "start", "-config", cfg)
	cmd.Env = e2eutil.Env(home, "AGENTUSE_UI_ADDR=127.0.0.1:0")
	process := e2eutil.Start(t, cmd)
	var base, token string
	e2eutil.WaitFor(t, 10*time.Second, "both endpoint connections", func() bool {
		for _, p := range platforms {
			ds, e := p.c.ListDevices(ctx, "client-user")
			if e != nil || len(ds) != 1 || ds[0].Status != "online" ||
				!slices.ContainsFunc(ds[0].Harnesses, func(h agentuse.DeviceHarness) bool { return h.Harness == "fake" && h.Available }) {
				return false
			}
		}
		b, e := os.ReadFile(filepath.Join(home, ".agentuse", "ui.addr"))
		if e != nil {
			return false
		}
		base = strings.TrimSpace(string(b))
		b, e = os.ReadFile(filepath.Join(home, ".agentuse", "ui.token"))
		token = strings.TrimSpace(string(b))
		return e == nil
	})
	// A second data directory and a free UI port must not start another
	// worker on this machine. Both remote connections must remain usable.
	{
		other := t.TempDir()
		timeout, done := context.WithTimeout(ctx, 5*time.Second)
		if err := os.MkdirAll(filepath.Join(other, ".agentuse"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(other, ".agentuse", "setting.yaml"), []byte("server: {enabled: false}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		dup := exec.CommandContext(timeout, cli, "start", "--config", filepath.Join(other, ".agentuse", "profiles"))
		dup.Env = e2eutil.Env(other, "AGENTUSE_UI_ADDR=127.0.0.1:0")
		out, err := dup.CombinedOutput()
		done()
		if err == nil || !strings.Contains(string(out), "已启动 AgentUse Client") {
			t.Fatalf("duplicate Client: %v %s", err, out)
		}
	}
	get := func(path string, out any) int {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, "GET", base+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		if out != nil {
			if e = json.NewDecoder(resp.Body).Decode(out); e != nil {
				t.Fatal(path, e)
			}
		}
		return resp.StatusCode
	}
	var eps struct {
		Items []struct {
			ID  string `json:"endpoint_id"`
			Key string `json:"device_key"`
		}
	}
	if status := get("/api/endpoints", &eps); status != 200 || len(eps.Items) != 3 {
		t.Fatal(status, eps)
	}
	for _, e := range eps.Items {
		if e.Key != "" {
			t.Fatal("device key leaked")
		}
	}
	var inventory []struct{ Name, Path, Server string }
	if status := get("/api/harnesses", &inventory); status != http.StatusOK {
		t.Fatal(status)
	}
	paths := map[string]string{}
	for _, adapter := range inventory {
		if adapter.Name == "fake" {
			paths[adapter.Server] = adapter.Path
		}
	}
	if first, second := paths[platforms[0].c.BaseURL], paths[platforms[1].c.BaseURL]; first == "" || second == "" || first == second {
		t.Fatalf("servers share the same adapter cache: %v", paths)
	}
	for _, p := range platforms {
		if _, e := p.c.CreateAgent(ctx, "client-user", agentuse.CreateAgentRequest{ID: "client-agent", AgentConfig: agentuse.AgentConfig{Name: "Client agent", Manager: agentuse.AgentRuntime{DeviceID: p.device.ID, Harness: "fake"}, Executors: []agentuse.AgentRuntime{{DeviceID: p.device.ID, Harness: "fake"}}}}); e != nil {
			t.Fatal(e)
		}
		created, e := p.c.CreateConversation(ctx, "client-user", agentuse.CreateConversationRequest{Prompt: "ledger", ToAgentIDs: []string{"client-agent"}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = p.c.WaitMessageRuns(ctx, "client-user", created.Conversation.ID, created.Message.ID, 30*time.Millisecond); e != nil {
			t.Fatal(e)
		}
		prefix := "/api/conversations/" + url.PathEscape(p.endpoint) + "/" + created.Conversation.ID
		var sessions struct {
			Items []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			}
		}
		e2eutil.WaitFor(t, 5*time.Second, "local session finalized", func() bool {
			return get(prefix+"/sessions", &sessions) == 200 && len(sessions.Items) == 1 && sessions.Items[0].Status == "idle"
		})
		path := prefix + "/sessions/" + sessions.Items[0].ID
		var rows struct {
			Items []struct {
				RunID     string          `json:"run_id"`
				Status    string          `json:"status"`
				Usage     *agentuse.Usage `json:"usage"`
				Confirmed bool            `json:"server_confirmed"`
			}
		}
		if status := get(path+"/runs", &rows); status != 200 || len(rows.Items) != 1 || rows.Items[0].Status != "completed" || rows.Items[0].Usage == nil || rows.Items[0].Usage.InputTokens != 1234 {
			t.Fatal(status, rows)
		}
		var usage any
		if status := get(path+"/usage", &usage); status != 200 {
			t.Fatal(status)
		}
		dir := filepath.Join(home, ".agentuse", "workspace", p.endpoint, created.Conversation.ID)
		if st, e := os.Stat(filepath.Join(dir, "workspace")); e != nil || !st.IsDir() {
			t.Fatal("workspace missing", e)
		}
		runs, e := filepath.Glob(filepath.Join(dir, "sessions", "*", "runs", "*.jsonl"))
		if e != nil || len(runs) != 1 {
			t.Fatal(runs, e)
		}
		// A second run reuses the same local session and workspace.
		next, e := p.c.SendMessage(ctx, "client-user", created.Conversation.ID, agentuse.MessageRequest{Prompt: "ledger again", ToAgentIDs: []string{"client-agent"}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = p.c.WaitMessageRuns(ctx, "client-user", created.Conversation.ID, next.Message.ID, 30*time.Millisecond); e != nil {
			t.Fatal(e)
		}
		e2eutil.WaitFor(t, 5*time.Second, "second local run", func() bool { return get(path+"/runs", &rows) == 200 && len(rows.Items) == 2 })
	}
	for _, path := range []string{"/api/runs", "/api/usage", "/api/stats"} {
		if status := get(path, nil); status != 404 {
			t.Fatal("global scan route", path, status)
		}
	}
	resp, e := http.Get(base + "/")
	if e != nil {
		t.Fatal(e)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "id=\"root\"") {
		t.Fatal("frontend missing", resp.StatusCode)
	}
	cmd = exec.Command(cli, "client", "ui", "-config", cfg)
	cmd.Env = e2eutil.Env(home)
	if link := e2eutil.MustRun(t, cmd); !strings.Contains(link, "#token=") {
		t.Fatal("token is not a fragment", link)
	}
	process.Stop()
	statusIs := func(i int, status string) bool {
		devices, err := platforms[i].c.ListDevices(ctx, "client-user")
		return err == nil && len(devices) == 1 && devices[0].Status == status
	}
	e2eutil.WaitFor(t, 5*time.Second, "both profiles disconnected", func() bool { return statusIs(0, "offline") && statusIs(1, "offline") })
	if err := os.WriteFile(filepath.Join(filepath.Dir(cfg), "setting.yaml"), []byte("profiles: [work]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	selected := exec.Command(cli, "start", "--config", cfg)
	selected.Env = e2eutil.Env(home, "AGENTUSE_UI_ADDR=127.0.0.1:0")
	one := e2eutil.Start(t, selected)
	e2eutil.WaitFor(t, 10*time.Second, "selected profile connected", func() bool { return statusIs(0, "online") })
	if !statusIs(1, "offline") {
		t.Fatal("unselected profile connected")
	}
	one.Stop()
	if _, e = os.Stat(filepath.Join(home, ".agentuse", "ledger.db")); !os.IsNotExist(e) {
		t.Fatal("client created SQLite storage")
	}
}

func TestClientNativeSessionsShareWorkspaceAndRunConcurrently(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse"), t.TempDir())
	cli := e2eutil.Binary(t, "agentuse")
	fake := e2eutil.Binary(t, "fakeharness")
	home := t.TempDir()
	cfg := filepath.Join(home, ".agentuse", "profiles")
	os.MkdirAll(filepath.Dir(cfg), 0700)
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{"claude": map[string]any{"command": fake}, "codex": map[string]any{"command": fake}}})
	c := agentuse.New(server.URL, server.AdminToken)
	publishTestHarnesses(t, cfg, c)
	e2eutil.MustCreateUser(t, ctx, c, "native-user")
	d, e := c.CreateDevice(ctx, "native-user", "shared workspace")
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(cli, "client", "register", "-server", server.URL, "-server-pin", d.SetupServerPin)
	cmd.Stdin = strings.NewReader(d.SetupToken)
	cmd.Env = e2eutil.Env(home)
	e2eutil.MustRun(t, cmd)
	cmd = exec.Command(cli, "start")
	cmd.Env = nativeHarnessEnv(home, cfg)
	e2eutil.Start(t, cmd)
	waitOnline(t, c, "native-user", d.ID, 2)
	for _, h := range []string{"codex", "claude"} {
		if _, e = c.CreateAgent(ctx, "native-user", agentuse.CreateAgentRequest{ID: h, AgentConfig: agentuse.AgentConfig{Name: h, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: h}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: h}}}}); e != nil {
			t.Fatal(e)
		}
	}
	first, e := c.CreateConversation(ctx, "native-user", agentuse.CreateConversationRequest{Prompt: "wait-steer", ToAgentIDs: []string{"codex", "claude"}})
	if e != nil {
		t.Fatal(e)
	}
	e2eutil.WaitFor(t, 10*time.Second, "two native runs active for the same message", func() bool {
		detail, e := c.GetConversation(ctx, "native-user", first.Conversation.ID)
		if e != nil || len(detail.Runs) != 2 {
			return false
		}
		return detail.Runs[0].Status == "running" && detail.Runs[1].Status == "running" && len(detail.Events) >= 4
	})
	u, _ := url.Parse(server.URL)
	ep := "http---" + strings.ReplaceAll(u.Host, ":", "%3A")
	dir := filepath.Join(home, ".agentuse", "workspace", ep, first.Conversation.ID)
	sessions, e := filepath.Glob(filepath.Join(dir, "sessions", "*", "session.yaml"))
	if e != nil || len(sessions) != 2 {
		t.Fatal("missing parallel sessions", sessions, e)
	}
	for _, p := range sessions {
		data, _ := os.ReadFile(p)
		if strings.Contains(string(data), "work_root:") {
			t.Fatal("duplicated workspace path in session", string(data))
		}
	}
	if _, e = os.Stat(filepath.Join(dir, "workspace")); e != nil {
		t.Fatal(e)
	}
	extra, e := c.SendMessage(ctx, "native-user", first.Conversation.ID, agentuse.MessageRequest{Prompt: "parallel-proof", ToAgentIDs: []string{"codex", "claude"}})
	if e != nil || len(extra.Runs) != 0 {
		t.Fatal("did not steer both active runs", extra, e)
	}
	detail, e := c.WaitMessageRuns(ctx, "native-user", first.Conversation.ID, extra.Message.ID, 30*time.Millisecond)
	if e != nil {
		t.Fatal(e)
	}
	if len(detail.Runs) != 3 {
		t.Fatal("client native runs were merged or split", detail.Runs)
	}
	for _, r := range detail.Runs {
		if r.Status != "completed" {
			t.Fatal("parallel run failed", r)
		}
	}
}

func TestClientLocalHarnessWithoutRegistration(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	home := t.TempDir()
	cfg := filepath.Join(home, ".agentuse", "profiles")
	os.MkdirAll(filepath.Dir(cfg), 0700)
	if err := os.WriteFile(filepath.Join(home, ".agentuse", "setting.yaml"), []byte("server: {enabled: false}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fake := e2eutil.Binary(t, "fakeharness")
	cli := e2eutil.Binary(t, "agentuse")
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{"fake": map[string]any{"command": fake}, "claude": map[string]any{"disabled": true}, "codex": map[string]any{"disabled": true}}})
	cmd := exec.Command(cli, "start")
	cmd.Env = e2eutil.Env(home, "AGENTUSE_UI_ADDR=127.0.0.1:0")
	process := e2eutil.Start(t, cmd)
	var base, token string
	e2eutil.WaitFor(t, 5*time.Second, "standalone local client", func() bool {
		b, e := os.ReadFile(filepath.Join(home, ".agentuse", "ui.addr"))
		if e != nil {
			return false
		}
		base = strings.TrimSpace(string(b))
		b, e = os.ReadFile(filepath.Join(home, ".agentuse", "ui.token"))
		token = strings.TrimSpace(string(b))
		return e == nil
	})
	request := func(method, path string, body any, out any) int {
		t.Helper()
		var data io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			data = strings.NewReader(string(b))
		}
		r, _ := http.NewRequestWithContext(ctx, method, base+path, data)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		response, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		if out != nil {
			if e = json.NewDecoder(response.Body).Decode(out); e != nil {
				t.Fatal(e)
			}
		}
		return response.StatusCode
	}
	var endpoints struct {
		Items []struct {
			ID string `json:"endpoint_id"`
		}
	}
	if status := request("GET", "/api/endpoints", nil, &endpoints); status != 200 || len(endpoints.Items) != 1 || endpoints.Items[0].ID != "local" {
		t.Fatal(status, endpoints)
	}
	var c struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if status := request("POST", "/api/local/conversations", map[string]any{"title": "本地调试 / 自定义字符串"}, &c); status != 201 || c.Title != "本地调试 / 自定义字符串" {
		t.Fatal(status, c)
	}
	var run struct {
		Session string `json:"session_id"`
		Run     string `json:"run_id"`
	}
	if status := request("POST", "/api/local/conversations/"+c.ID+"/runs", map[string]any{"harness": "fake", "prompt": "ledger"}, &run); status != 202 {
		t.Fatal(status, run)
	}
	var result struct {
		Status    string          `json:"status"`
		Output    string          `json:"output"`
		Confirmed bool            `json:"server_confirmed"`
		Usage     *agentuse.Usage `json:"usage"`
	}
	path := "/api/conversations/local/" + c.ID + "/sessions/" + run.Session + "/runs/" + run.Run
	e2eutil.WaitFor(t, 5*time.Second, "standalone custom harness result", func() bool {
		return request("GET", path, nil, &result) == 200 && result.Status == "completed"
	})
	if result.Output != "ledger result" || result.Usage == nil || result.Usage.InputTokens != 1234 {
		t.Fatal(result)
	}
	if _, e := os.Stat(cfg); !os.IsNotExist(e) {
		t.Fatal("local endpoint was written to profiles", e)
	}
	process.Stop()
	cmd = exec.Command(cli, "start")
	cmd.Env = e2eutil.Env(home, "AGENTUSE_UI_ADDR=127.0.0.1:0")
	e2eutil.Start(t, cmd)
	e2eutil.WaitFor(t, 5*time.Second, "restarted local client", func() bool {
		b, e := os.ReadFile(filepath.Join(home, ".agentuse", "ui.addr"))
		if e != nil {
			return false
		}
		base = strings.TrimSpace(string(b))
		return request("GET", path, nil, &result) == 200 && result.Status == "completed"
	})
}
