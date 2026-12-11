package session

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

func TestRunProcessFromHarness(t *testing.T) {
	e2eutil.Skip(t)
	server := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	client := agentuse.New(server.URL, server.AdminToken)
	cli := e2eutil.Binary(t, "agentuse")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	user := "trace-user"
	e2eutil.MustCreateUser(t, ctx, client, user)
	home := t.TempDir()
	source, err := os.ReadFile("../../../harnessctl/tests/fake_backend.py")
	if err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(home, "codex")
	if err := os.WriteFile(native, source, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".agentuse", "endpoints.yaml")
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{
		"codex": map[string]any{"command": native},
		"pi":    map[string]any{"disabled": true},
	}})
	publishTestHarnesses(t, cfg, client)
	device, err := client.CreateDevice(ctx, user, "trace device")
	if err != nil {
		t.Fatal(err)
	}
	reg := exec.Command(cli, "register", "--server", server.URL, "--server-pin", device.SetupServerPin, "--config", cfg)
	reg.Env, reg.Stdin = e2eutil.Env(home), strings.NewReader(device.SetupToken)
	e2eutil.MustRun(t, reg)
	daemon := exec.Command(cli, "daemon", "--config", cfg)
	daemon.Env = nativeHarnessEnv(home, cfg)
	e2eutil.Start(t, daemon)
	var id string
	e2eutil.WaitFor(t, 20*time.Second, "trace device online", func() bool {
		devices, err := client.ListDevices(ctx, user)
		if err != nil || len(devices) != 1 || devices[0].Status != "online" || len(devices[0].Harnesses) != 1 {
			return false
		}
		harness := devices[0].Harnesses[0]
		if harness.Harness != "codex" || harness.Version != "" || harness.HarnessRevision != "" {
			t.Fatalf("built-in report should contain availability only: %+v", harness)
		}
		id = devices[0].ID
		return true
	})
	if _, err := client.SetDeviceHarness(ctx, user, id, "codex", true); err != nil {
		t.Fatal(err)
	}
	a, err := client.CreateAgent(ctx, user, agentuse.CreateAgentRequest{AgentConfig: agentuse.AgentConfig{Name: "Trace", Manager: agentuse.AgentRuntime{DeviceID: id, Harness: "codex"}, Executors: []agentuse.AgentRuntime{{DeviceID: id, Harness: "codex"}}}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := client.CreateConversation(ctx, user, agentuse.CreateConversationRequest{Prompt: "process-trace", ToAgentIDs: []string{a.ID}})
	if err != nil {
		t.Fatal(err)
	}
	result := wait(t, client, user, created.Conversation.ID)
	if len(result.Runs) != 1 || result.Runs[0].Status != "completed" {
		t.Fatalf("run did not complete: %+v", result.Runs)
	}
	if result.Runs[0].HarnessRevision != "" {
		t.Fatalf("Server persisted a built-in Harness revision: %+v", result.Runs[0])
	}
	var kinds []string
	for _, event := range result.Events {
		if protocol.IsProcessEvent(event.Kind) || event.Kind == "message" {
			kinds = append(kinds, event.Kind)
			if event.RunID != result.Runs[0].ID || strings.Contains(string(event.Payload), "PRIVATE_REASONING") {
				t.Fatalf("invalid process event: %+v", event)
			}
		}
	}
	expected := []string{protocol.EventThinkingProcess, protocol.EventThinkingProcess,
		protocol.EventPrettyTrace, protocol.EventPrettyTrace, protocol.EventThinkingProcess, "message"}
	if !slices.Equal(kinds, expected) {
		t.Fatalf("unexpected process events: %v", kinds)
	}
}
