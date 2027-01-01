package session

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/clientprofile"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

// Exercise the real scheduler, builtin adapter and event receipts with no
// enrollment or external Server. Only the model executable is a fixture.
func TestServerDispatchToSelf(t *testing.T) {
	e2eutil.Skip(t)
	home := t.TempDir()
	dir := filepath.Join(home, ".agentuse")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "setting.yaml"), []byte("server: {enabled: true}\nharness: {enabled: true}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fake := e2eutil.Binary(t, "fakeharness")
	if err := os.Symlink(fake, filepath.Join(home, "claude")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	srv := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse"), home)
	c := sdk.New(srv.URL, srv.AdminToken)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin, err := c.Me(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var id string
	e2eutil.WaitFor(t, 15*time.Second, "Server local execution", func() bool {
		devices, e := c.ListDevices(ctx, admin.ID)
		if e != nil || len(devices) != 1 || devices[0].Status != "online" {
			return false
		}
		id = devices[0].ID
		for _, h := range devices[0].Harnesses {
			if h.Harness == "claude" && h.Available {
				return true
			}
		}
		return false
	})
	check := exec.Command(e2eutil.Binary(t, "agentuse"), "client", "status", "--profile", "self")
	check.Env = e2eutil.Env(home)
	if status := e2eutil.MustRun(t, check); !strings.Contains(status, id) || !strings.Contains(status, "正常") || !strings.Contains(status, "运行中") {
		t.Fatal("cannot reach self profile")
	}
	if _, err := c.ResetDevice(ctx, admin.ID, id); err == nil {
		t.Fatal("self cannot be re-enrolled")
	}
	runtime := sdk.AgentRuntime{DeviceID: id, Harness: "claude"}
	_, err = c.CreateAgent(ctx, admin.ID, sdk.CreateAgentRequest{ID: "local-test", AgentConfig: sdk.AgentConfig{Name: "Local", Manager: runtime, Executors: []sdk.AgentRuntime{runtime}}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx, admin.ID, sdk.CreateConversationRequest{Prompt: "hello-self", ToAgentIDs: []string{"local-test"}})
	if err != nil {
		t.Fatal(err)
	}
	e2eutil.WaitFor(t, 20*time.Second, "local result", func() bool {
		detail, e := c.GetConversation(ctx, admin.ID, created.Conversation.ID)
		if e != nil || len(detail.Runs) == 0 {
			return false
		}
		r := detail.Runs[0]
		if r.Status == "failed" {
			t.Fatal(r.Error)
		}
		return r.Status == "completed" && strings.Contains(r.Output, "hello-self")
	})
	files, _ := filepath.Glob(filepath.Join(dir, "profiles", "*.yaml"))
	if len(files) != 1 || filepath.Base(files[0]) != "self.yaml" {
		t.Fatal("created local profile", files)
	}
	p, err := clientprofile.Read(files[0])
	if err != nil || p.ID() != id || !strings.HasPrefix(p.ServerURL, "http://127.0.0.1:") || p.Auth.Fingerprint == "" {
		t.Fatalf("invalid loopback profile: %v", err)
	}
}

// An installation with an upstream can opt into Server and attach to both
// endpoints without registering a second machine or starting a second Client.
func TestSelfAndUpstream(t *testing.T) {
	e2eutil.Skip(t)
	bin := e2eutil.Binary(t, "agentuse")
	up := e2eutil.StartServer(t, bin, t.TempDir())
	api := sdk.New(up.URL, up.AdminToken)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	remote, err := api.CreateDevice(ctx, "", "relay")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	register := exec.Command(bin, "client", "register", "--profile", "work", "--server", up.URL, "--server-pin", remote.SetupServerPin)
	register.Env, register.Stdin = e2eutil.Env(home), strings.NewReader(remote.SetupToken)
	e2eutil.MustRun(t, register)
	enable := exec.Command(bin, "server", "enable")
	enable.Env = e2eutil.Env(home)
	e2eutil.MustRun(t, enable)
	local := e2eutil.StartServer(t, bin, home)
	localAPI := sdk.New(local.URL, local.AdminToken)
	e2eutil.WaitFor(t, 15*time.Second, "self and work online", func() bool {
		d, err := api.ListDevices(ctx, "")
		if err != nil || len(d) != 1 || d[0].ID != remote.ID || d[0].Status != "online" {
			return false
		}
		self, err := localAPI.ListDevices(ctx, "")
		return err == nil && len(self) == 1 && strings.HasPrefix(self[0].ID, "self-") && self[0].Status == "online"
	})
}
