package install

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

// Exercise the three actual binaries. The machine has no public listener:
// the application binds only to the test process's loopback interface.
func TestManagedDevicePorts(t *testing.T) {
	e2eutil.Skip(t)
	t.Run("path", func(t *testing.T) { testManagedPorts(t, false, false) })
	t.Run("sandbox", func(t *testing.T) { testManagedPorts(t, false, true) })
	t.Run("domain", func(t *testing.T) { testManagedPorts(t, true, false) })
}

func testManagedPorts(t *testing.T, domain, sandbox bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	bin := e2eutil.Binary(t, "agentuse-server")
	var address, token, origin string
	if domain {
		address, token = startPreviewServer(t, bin)
		origin = previewMainOrigin
	} else {
		var flags []string
		if sandbox {
			flags = append(flags, "--security-preview-sandbox")
		}
		address, token = startPortServer(t, bin, flags...)
		origin = address
	}
	client := filepath.Join(t.TempDir(), "agentuse")
	copyFile(t, e2eutil.Binary(t, "agentuse"), client, 0755)
	proxy := e2eutil.Binary(t, "agentuse-proxy")
	companion := filepath.Join(filepath.Dir(client), "agentuse-proxy")
	if err := os.Symlink(proxy, companion); err != nil {
		t.Fatal(err)
	}
	api := sdk.New(address, token)
	device, err := api.CreateDevice(ctx, "", "Managed ports")
	if err != nil {
		t.Fatal(err)
	}
	id := device.ID
	member, err := api.CreateUser(ctx, sdk.CreateUserRequest{Name: "Member", Email: "member@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	other := sdk.New(address, member.Token)
	home := t.TempDir()
	if err := os.Symlink(e2eutil.Binary(t, "fakeharness"), filepath.Join(home, "claude")); err != nil {
		t.Fatal(err)
	}
	register := exec.Command(client, "register", "--server", address, "--server-pin", device.SetupServerPin)
	register.Env = e2eutil.Env(home)
	register.Stdin = strings.NewReader(device.SetupToken)
	e2eutil.MustRun(t, register)
	serve := func(text string) int {
		app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/redirect" {
				http.SetCookie(w, &http.Cookie{Name: "app", Value: "ok", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "agentuse_token", Value: "bad", Path: "/"})
				w.Header().Set("Clear-Site-Data", "*")
				http.Redirect(w, r, "/assets/a%2Fb?x=1", http.StatusFound)
				return
			}
			if r.URL.Path != "/" {
				fmt.Fprintf(w, "%s %s %s %s", r.RequestURI, r.Header.Get("X-Forwarded-Prefix"), r.Header.Get("Cookie"), r.Header.Get("Authorization"))
				return
			}
			fmt.Fprint(w, text)
		}))
		t.Cleanup(app.Close)
		return app.Listener.Addr().(*net.TCPAddr).Port
	}
	first, second := serve("first"), serve("second")
	if _, err := other.CreateDevicePort(ctx, id, sdk.DevicePortRequest{Port: first}); !sdk.IsStatus(err, 404) {
		t.Fatal("non-owner can configure", err)
	}
	port, err := api.CreateDevicePort(ctx, id, sdk.DevicePortRequest{Name: "App", Port: first})
	root, host := "/proxy/"+port.ID+"/", ""
	wantURL := root
	if domain {
		root, host = "/", port.ID+".preview.example.net"
		wantURL = "https://" + host + "/"
	}
	if err != nil || !port.Enabled || port.Online || port.Shared || port.URL != wantURL {
		t.Fatalf("offline config: %#v %v", port, err)
	}
	if list, err := other.ListDevicePorts(ctx, id); err != nil || len(list.Ports) != 0 {
		t.Fatal("private port leaked", err)
	}

	start := func() *e2eutil.Proc {
		daemon := exec.Command(client, "daemon")
		daemon.Env = e2eutil.Env(home, "PATH="+home+string(os.PathListSeparator)+os.Getenv("PATH"))
		return e2eutil.Start(t, daemon)
	}
	daemon := start()
	await := func(want int) {
		t.Helper()
		e2eutil.WaitFor(t, 15*time.Second, "managed port online", func() bool {
			list, err := api.ListDevicePorts(ctx, id)
			return err == nil && list.Available && len(list.Ports) == 1 && list.Ports[0].ID == port.ID && list.Ports[0].Port == want && list.Ports[0].Online
		})
	}
	await(first)
	pid := func() int {
		out := e2eutil.MustRun(t, exec.Command("ps", "-axo", "ppid=,pid=,comm="))
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[0] == strconv.Itoa(daemon.Cmd.Process.Pid) && filepath.Base(fields[2]) == "agentuse-proxy" {
				n, _ := strconv.Atoi(fields[1])
				return n
			}
		}
		return 0
	}
	original := pid()
	if original <= 0 {
		t.Fatal("missing independent proxy process")
	}
	assertControl := func() {
		t.Helper()
		ds, err := api.ListDevices(ctx, "")
		if err != nil || len(ds) != 1 || ds[0].Status != sdk.DeviceOnline || !slices.Contains(ds[0].Capabilities, protocol.CapabilityDevicePorts) {
			t.Fatal("execution channel lost", err)
		}
	}
	assertControl()
	// The standalone proxy must not take over the managed tunnel.
	credentials, err := filepath.Glob(filepath.Join(home, ".agentuse", "profiles", "*.yaml"))
	if err != nil || len(credentials) != 1 {
		t.Fatal("missing credentials", err)
	}
	manual := e2eutil.Start(t, exec.Command(proxy, "--profile", credentials[0], "--forward", fmt.Sprintf("manual=%d", first)))
	defer manual.Stop()
	preview := func(bearer, want string) *http.Cookie {
		t.Helper()
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		defer client.CloseIdleConnections()
		req, _ := http.NewRequestWithContext(ctx, "POST", address+"/apis/agentuse.net/v1/namespaces/default/devices/proxy/previews/"+port.ID+"/open", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Origin", origin)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		page, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		m := previewTicket.FindSubmatch(page)
		if len(m) != 2 || !strings.Contains(string(page), wantURL+"_agentuse_preview/session") {
			t.Fatal("failed to issue preview ticket", resp.StatusCode)
		}
		form := url.Values{"ticket": {string(m[1])}}
		req, _ = http.NewRequestWithContext(ctx, "POST", address+root+"_agentuse_preview/session", strings.NewReader(form.Encode()))
		req.Host = host
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		resp, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 303 || resp.Header.Get("Location") != root || len(resp.Cookies()) != 1 ||
			resp.Cookies()[0].Path != root || !resp.Cookies()[0].HttpOnly || resp.Cookies()[0].Secure != domain {
			t.Fatal("ticket exchange", resp.StatusCode)
		}
		cookie := resp.Cookies()[0]
		checkPortResponse(t, ctx, address+root, host, cookie, 200, want)
		return cookie
	}
	oldCookie := preview(token, "first")
	if events, err := api.DevicePortHistory(ctx, id); err != nil || len(events) != 2 || events[0].Action != "preview" || events[1].ActorType != "human" || events[1].TTLMinutes != 60 {
		t.Fatal("preview audit", events, err)
	}
	if !domain {
		checkPathPreview(t, ctx, address, root, oldCookie, sandbox)
	}
	secondPort, err := api.CreateDevicePort(ctx, id, sdk.DevicePortRequest{Port: second})
	if err != nil {
		t.Fatal(err)
	}
	e2eutil.WaitFor(t, 5*time.Second, "two ports on one tunnel", func() bool {
		list, err := api.ListDevicePorts(ctx, id)
		return err == nil && len(list.Ports) == 2 && list.Ports[0].Online && list.Ports[1].Online
	})
	if !domain {
		checkPortResponse(t, ctx, address+secondPort.URL, "", oldCookie, 403, "")
	}
	if err := api.DeleteDevicePort(ctx, id, secondPort.ID); err != nil {
		t.Fatal(err)
	}
	checkPortResponse(t, ctx, address+root, host, oldCookie, 200, "first")
	port, err = api.UpdateDevicePort(ctx, id, port.ID, sdk.DevicePortRequest{Name: "Second", Port: second, Access: []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: "NamespaceMembers"}, Role: "user"}}})
	if err != nil {
		t.Fatal(err)
	}
	checkPortResponse(t, ctx, address+root, host, oldCookie, 403, "")
	await(second)
	if pid() != original {
		t.Fatal("hot reload restarted Proxy")
	}
	shared := preview(member.Token, "second")
	ownerSession := preview(token, "second")
	single := []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: "User", Name: member.User.ID}, Role: "viewer"}}
	if err = api.SetResourceAccess(ctx, "", "deviceports", port.ID, single); err != nil {
		t.Fatal(err)
	}
	checkPortResponse(t, ctx, address+root, host, shared, 403, "")
	checkPortResponse(t, ctx, address+root, host, ownerSession, 200, "second")
	if list, err := other.ListDevicePorts(ctx, id); err != nil || len(list.Ports) != 1 || list.Ports[0].URL != "" || list.Ports[0].AccessRole != "viewer" {
		t.Fatal("invalid viewer projection", list, err)
	}
	single[0].Role = "user"
	if err = api.SetResourceAccess(ctx, "", "deviceports", port.ID, single); err != nil {
		t.Fatal(err)
	}
	shared = preview(member.Token, "second")
	if list, err := other.ListDevicePorts(ctx, id); err != nil || len(list.Ports) != 1 {
		t.Fatal("shared port unavailable", err)
	}
	port, err = api.UpdateDevicePort(ctx, id, port.ID, sdk.DevicePortRequest{Port: second, Access: []sdk.AccessGrant{}})
	if err != nil {
		t.Fatal(err)
	}
	checkPortResponse(t, ctx, address+root, host, shared, 403, "")
	// Make the companion temporarily unavailable so that the next task
	// must complete while no managed Proxy process can run.
	if err := os.Remove(companion); err != nil {
		t.Fatal(err)
	}
	child, err := os.FindProcess(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Kill(); err != nil {
		t.Fatal(err)
	}
	e2eutil.WaitFor(t, 5*time.Second, "proxy disconnected", func() bool {
		list, err := api.ListDevicePorts(ctx, id)
		return err == nil && len(list.Ports) == 1 && !list.Ports[0].Online && pid() == 0
	})
	assertControl()
	runWhileProxyDown(t, ctx, api, id)
	if err := os.Symlink(proxy, companion); err != nil {
		t.Fatal(err)
	}
	e2eutil.WaitFor(t, 15*time.Second, "replacement proxy", func() bool { n := pid(); return n > 0 && n != original })
	await(second)
	assertControl()
	preview(token, "second")
	{
		prompt := fmt.Sprintf("test-preview %d %d", first, os.Getpid())
		if domain {
			prompt += " keep"
		}
		c, err := api.CreateConversation(ctx, "", sdk.CreateConversationRequest{Prompt: prompt, ToAgentIDs: []string{"resilient"}})
		if err != nil {
			t.Fatal(err)
		}
		wait, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		result, err := api.WaitMessageRuns(wait, "", c.Conversation.ID, c.Message.ID, 50*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Runs) != 1 {
			t.Fatal("missing run")
		}
		if domain {
			if !strings.Contains(result.Runs[0].Output, "preview ready") {
				t.Fatal(result.Runs[0].Output)
			}
			originalPort, originalURL, originalHost := port, wantURL, host
			e2eutil.WaitFor(t, 5*time.Second, "reported process online", func() bool {
				list, err := api.ListDevicePorts(ctx, id)
				if err != nil {
					return false
				}
				for _, p := range list.Ports {
					if p.Port == first && p.Online && strings.HasSuffix(p.NodeID, fmt.Sprintf("-pid-%d", os.Getpid())) {
						port = p
						return true
					}
				}
				return false
			})
			host = port.ID + ".preview.example.net"
			wantURL = "https://" + host + "/"
			preview(token, "first")
			if err := api.DeleteDevicePort(ctx, id, port.ID); err != nil {
				t.Fatal(err)
			}
			port, wantURL, host = originalPort, originalURL, originalHost
		} else {
			if !strings.Contains(result.Runs[0].Output, "preview closed") {
				t.Fatalf("context port command failed: %v", result.Runs[0].Output)
			}
			events, err := api.DevicePortHistory(ctx, id)
			if err != nil || len(events) < 2 || events[0].Action != "close" || events[1].Action != "open" || events[1].RunID != result.Runs[0].ID || events[1].ActorType != "ai" || events[1].TTLMinutes != 15 || events[1].ConversationID != c.Conversation.ID {
				t.Fatal("AI audit", events, err)
			}
		}
	}
	off := false
	if _, err := api.UpdateDevicePort(ctx, id, port.ID, sdk.DevicePortRequest{Port: second, Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	e2eutil.WaitFor(t, 6*time.Second, "last disabled port stops proxy", func() bool { return pid() == 0 })
	assertControl()
	on := true
	if _, err := api.UpdateDevicePort(ctx, id, port.ID, sdk.DevicePortRequest{Port: first, Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	await(first)
	daemon.Stop()
	daemon = start()
	await(first)
	preview(token, "first")
	if err := api.DeleteDevicePort(ctx, id, port.ID); err != nil {
		t.Fatal(err)
	}
	e2eutil.WaitFor(t, 6*time.Second, "last deleted port stops proxy", func() bool { return pid() == 0 })
	if list, err := api.ListDevicePorts(ctx, id); err != nil || len(list.Ports) != 0 {
		t.Fatal("deleted port still listed", err)
	}
	daemon.Stop()
	config := filepath.Join(home, ".agentuse", "setting.yaml")
	content, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := yaml.Unmarshal(content, &saved); err != nil {
		t.Fatal(err)
	}
	saved["disable_device_ports"] = []string{strings.TrimSuffix(filepath.Base(credentials[0]), ".yaml")}
	raw, err := yaml.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateDevicePort(ctx, id, sdk.DevicePortRequest{Port: first}); err != nil {
		t.Fatal(err)
	}
	daemon = start()
	e2eutil.WaitFor(t, 10*time.Second, "local opt-out", func() bool {
		ds, err := api.ListDevices(ctx, "")
		return err == nil && len(ds) == 1 && ds[0].Status == sdk.DeviceOnline && !slices.Contains(ds[0].Capabilities, protocol.CapabilityDevicePorts)
	})
	if pid() != 0 {
		t.Fatal("local opt-out ignored")
	}
}

func checkPortResponse(t *testing.T, ctx context.Context, endpoint, host string, cookie *http.Cookie, status int, want string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	req.Host = host
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status || (want != "" && string(data) != want) {
		t.Fatal("unexpected port response", resp.StatusCode, err)
	}
}

func runWhileProxyDown(t *testing.T, ctx context.Context, api *sdk.Client, deviceID string) {
	t.Helper()
	runtime := sdk.AgentRuntime{DeviceID: deviceID, Harness: "claude"}
	agent, err := api.CreateAgent(ctx, "", sdk.CreateAgentRequest{ID: "resilient", AgentConfig: sdk.AgentConfig{Name: "Control", Manager: runtime, Executors: []sdk.AgentRuntime{runtime}}})
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := api.CreateConversation(ctx, "", sdk.CreateConversationRequest{Title: "Proxy isolation"})
	if err != nil {
		t.Fatal(err)
	}
	id := conversation.Conversation.ID
	reply, err := api.SendMessage(ctx, "", id, sdk.MessageRequest{Prompt: "proxy-isolation-check", ToAgentIDs: []string{agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	detail, err := api.WaitMessageRuns(wait, "", id, reply.Message.ID, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Runs) != 1 || detail.Runs[0].Status != "completed" || !strings.Contains(detail.Runs[0].Output, "proxy-isolation-check") {
		t.Fatal("control task failed while proxy was down")
	}
}

func checkPathPreview(t *testing.T, ctx context.Context, address, root string, session *http.Cookie, sandbox bool) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	get := func(path string, cookies ...*http.Cookie) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "GET", address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer private")
		req.AddCookie(&http.Cookie{Name: "agentuse_token", Value: "private"})
		req.AddCookie(&http.Cookie{Name: "ingress", Value: "other"})
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	if get(root).StatusCode != http.StatusUnauthorized {
		t.Fatal("missing preview session accepted")
	}
	redirect := get(root+"redirect", session)
	location := redirect.Header.Get("Location")
	cookies := redirect.Cookies()
	if redirect.StatusCode != 302 || location != root+"assets/a%2Fb?x=1" || len(cookies) != 1 || cookies[0].Path != root || redirect.Header.Get("Clear-Site-Data") != "" {
		t.Fatalf("preview response escaped its prefix: %d %q", redirect.StatusCode, location)
	}
	resp := get(location, session, cookies[0])
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(body) != "/assets/a%2Fb?x=1 "+strings.TrimSuffix(root, "/")+" app=ok " {
		t.Fatalf("unexpected forwarded request %q: %v", body, err)
	}
	if got := resp.Header.Values("Referrer-Policy"); !slices.Equal(got, []string{"same-origin"}) {
		t.Fatalf("unexpected referrer policy %q", got)
	}
	if strings.Contains(strings.Join(resp.Header.Values("Content-Security-Policy"), ";"), "sandbox allow-scripts allow-forms") != sandbox {
		t.Fatalf("expected sandbox=%v, got %v", sandbox, resp.Header.Values("Content-Security-Policy"))
	}
}
