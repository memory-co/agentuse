package session

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

func TestManagedHarnessInstallSelectionRollbackAndPinnedSession(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	server := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse"), t.TempDir())
	admin := agentuse.New(server.URL, server.AdminToken)
	home := t.TempDir()
	cfg := filepath.Join(home, ".agentuse", "profiles")
	fixture := filepath.Join(t.TempDir(), "profiles")
	writeAdapterConfig(t, fixture, map[string]any{"harnesses": map[string]any{
		"fake": map[string]any{"command": e2eutil.Binary(t, "fakeharness")},
	}})
	folder := filepath.Join(filepath.Dir(fixture), "harness", "fake", "local")
	archives := [][]byte{zipTestHarness(t, folder, "1.0.0"), zipTestHarness(t, folder, "2.0.0")}
	versions := []agentuse.HarnessPackageVersion{}
	for _, archive := range archives {
		release, err := admin.PublishHarnessPackage(ctx, bytes.NewReader(archive))
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, *release)
	}
	items, err := admin.ListHarnessPackages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var custom agentuse.HarnessPackage
	for _, item := range items {
		if item.Name == "fake" {
			custom = item
		}
	}
	if len(items) != 1 || len(custom.Versions) != 2 || custom.SelectedVersionID != "" {
		t.Fatalf("unexpected startup catalog: %+v", items)
	}
	other, err := admin.CreateWorkspace(ctx, agentuse.CreateWorkspaceRequest{Name: "Different workspace"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.WithWorkspace(other.ID).DownloadHarnessPackage(ctx, versions[0].ID); !agentuse.IsStatus(err, 404) {
		t.Fatalf("custom releases must be isolated: %v", err)
	}
	if _, err := admin.WithWorkspace(other.ID).PublishHarnessPackage(ctx, bytes.NewReader(archives[0])); !agentuse.IsStatus(err, 409) {
		t.Fatalf("custom names must be unique across workspaces: %v", err)
	}
	for _, name := range []string{"codex", "claude", "claudecode", "agy", "pi"} {
		data := zipNamedTestHarness(t, folder, "1.0.0", name)
		if _, err := admin.PublishHarnessPackage(ctx, bytes.NewReader(data)); !agentuse.IsStatus(err, 409) {
			t.Fatalf("published reserved harness %s: %v", name, err)
		}
	}
	release, err := admin.PublishHarnessPackage(ctx, bytes.NewReader(archives[0]))
	if err != nil || release.ID != versions[0].ID {
		t.Fatalf("retry changed release: %+v %v", release, err)
	}
	body, err := admin.DownloadHarnessPackage(ctx, release.ID)
	if err != nil {
		t.Fatal(err)
	}
	downloaded, err := io.ReadAll(body)
	body.Close()
	if err != nil || !bytes.Equal(downloaded, archives[0]) {
		t.Fatal("historical package differs", err)
	}

	device, err := admin.CreateDevice(ctx, "", "empty cache")
	if err != nil {
		t.Fatal(err)
	}
	cli := e2eutil.Binary(t, "agentuse")
	// Count actual device connections, including any accidental catalog polling.
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var sockets atomic.Int32
	meter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == protocol.WSPath && strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			sockets.Add(1)
		}
		proxy.ServeHTTP(w, r)
	}))
	defer meter.Close()
	register := exec.Command(cli, "client", "register", "--server", meter.URL, "--server-pin", device.SetupServerPin, "--config", cfg)
	register.Env, register.Stdin = e2eutil.Env(home), strings.NewReader(device.SetupToken)
	e2eutil.MustRun(t, register)
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), "harness")); !os.IsNotExist(err) {
		t.Fatalf("register populated a cache: %v", err)
	}
	sockets.Store(0)
	daemon := exec.Command(cli, "start", "--config", cfg)
	daemon.Env = e2eutil.Env(home)
	e2eutil.Start(t, daemon)
	waitForRelease := func(v agentuse.HarnessPackageVersion) {
		t.Helper()
		e2eutil.WaitFor(t, 20*time.Second, "device reports "+v.Version, func() bool {
			devices, err := admin.ListDevices(ctx, "")
			idx := slices.IndexFunc(devices, func(d agentuse.Device) bool { return d.ID == device.ID })
			if err != nil || idx < 0 || devices[idx].Status != "online" {
				return false
			}
			for _, h := range devices[idx].Harnesses {
				if h.Harness == "fake" && h.Available && h.Version == v.Version && h.HarnessRevision == v.Revision {
					return true
				}
			}
			return false
		})
	}
	e2eutil.WaitFor(t, 10*time.Second, "device online without unpublished adapters", func() bool {
		devices, err := admin.ListDevices(ctx, "")
		idx := slices.IndexFunc(devices, func(d agentuse.Device) bool { return d.ID == device.ID })
		if err != nil || idx < 0 || devices[idx].Status != "online" {
			return false
		}
		for _, h := range devices[idx].Harnesses {
			if h.Harness == "fake" {
				t.Fatal("upload installed an unselected adapter")
			}
		}
		return true
	})
	if err := admin.SelectHarnessVersion(ctx, custom.ID, versions[0].ID); err != nil {
		t.Fatal(err)
	}
	waitForRelease(versions[0])
	agent, err := admin.CreateAgent(ctx, "", agentuse.CreateAgentRequest{AgentConfig: agentuse.AgentConfig{Name: "Managed", Manager: agentuse.AgentRuntime{DeviceID: device.ID, Harness: "fake"}, Executors: []agentuse.AgentRuntime{{DeviceID: device.ID, Harness: "fake"}}}})
	if err != nil {
		t.Fatal(err)
	}
	start := func(want agentuse.HarnessPackageVersion) (*agentuse.ConversationDetail, agentuse.Run) {
		t.Helper()
		created, err := admin.CreateConversation(ctx, "", agentuse.CreateConversationRequest{Prompt: "ledger", ToAgentIDs: []string{agent.ID}})
		if err != nil {
			t.Fatal(err)
		}
		detail := wait(t, admin, "", created.Conversation.ID)
		if len(detail.Runs) != 1 || detail.Runs[0].Status != "completed" || detail.Runs[0].HarnessRevision != want.Revision {
			t.Fatalf("new session did not use %s: %+v", want.Version, detail.Runs)
		}
		return detail, detail.Runs[0]
	}
	original, before := start(versions[0])
	if err := admin.SelectHarnessVersion(ctx, custom.ID, versions[1].ID); err != nil {
		t.Fatal(err)
	}
	waitForRelease(versions[1])
	start(versions[1])
	if _, err := admin.SendMessage(ctx, "", original.Conversation.ID, agentuse.MessageRequest{Prompt: "ledger", ToAgentIDs: []string{agent.ID}}); err != nil {
		t.Fatal(err)
	}
	resumed := wait(t, admin, "", original.Conversation.ID)
	if len(resumed.Runs) != 2 || resumed.Runs[1].SessionID != before.SessionID ||
		resumed.Runs[1].HarnessRevision != versions[0].Revision || resumed.Runs[1].Status != "completed" {
		t.Fatalf("old session did not keep the original adapter: %+v", resumed.Runs)
	}
	if err := admin.SelectHarnessVersion(ctx, custom.ID, versions[0].ID); err != nil {
		t.Fatal(err)
	}
	waitForRelease(versions[0])
	start(versions[0])
	// One main connection and two cache misses. No socket for the rollback.
	if got := sockets.Load(); got != 3 {
		t.Fatalf("opened %d device WebSockets, want 3", got)
	}
}
