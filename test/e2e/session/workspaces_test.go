package session

import (
	"bytes"
	"context"
	"net/http"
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

func TestOneClientConnectsToTwoWorkspacesOnOneServer(t *testing.T) {
	e2eutil.Skip(t)
	srv := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	cli := e2eutil.Binary(t, "agentuse")
	home := t.TempDir()
	cfg := filepath.Join(home, ".agentuse", "endpoints.yaml")
	writeAdapterConfig(t, cfg, map[string]any{"harnesses": map[string]any{
		"fake": map[string]any{"command": e2eutil.Binary(t, "fakeharness")},
	}})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	legacy := agentuse.New(srv.URL, srv.AdminToken)
	team, err := legacy.CreateWorkspace(ctx, agentuse.CreateWorkspaceRequest{Name: "Team"})
	if err != nil {
		t.Fatal(err)
	}
	type workspaceCase struct {
		id           string
		client       *agentuse.Client
		device       string
		agent        string
		harness      string
		conversation string
		message      string
	}
	workspaces := []workspaceCase{{id: "default", client: legacy, harness: "fake"}, {id: team.ID, client: legacy.WithWorkspace(team.ID), harness: "fake-team"}}
	for i := range workspaces {
		scope := &workspaces[i]
		dir := filepath.Join(filepath.Dir(cfg), "harness", "fake", "local")
		zip := zipNamedTestHarness(t, dir, "", scope.harness)
		if _, err := scope.client.PublishHarnessPackage(ctx, bytes.NewReader(zip)); err != nil {
			t.Fatal(err)
		}
		device, err := scope.client.CreateDevice(ctx, "", "same physical machine")
		if err != nil {
			t.Fatal(err)
		}
		scope.device = device.ID
		cmd := exec.Command(cli, "register", "--server", srv.URL, "--server-pin", device.SetupServerPin, "--workspace", scope.id, "--config", cfg)
		cmd.Stdin = strings.NewReader(device.SetupToken)
		cmd.Env = e2eutil.Env(home)
		e2eutil.MustRun(t, cmd)
	}
	cmd := exec.Command(cli, "daemon", "--config", cfg)
	cmd.Env = e2eutil.Env(home)
	e2eutil.Start(t, cmd)
	for i := range workspaces {
		scope := &workspaces[i]
		e2eutil.WaitFor(t, 15*time.Second, scope.id+" device online", func() bool {
			devices, err := scope.client.ListDevices(ctx, "")
			return err == nil && len(devices) == 1 && devices[0].ID == scope.device && devices[0].WorkspaceID == scope.id &&
				devices[0].Status == "online" && slices.ContainsFunc(devices[0].Harnesses, func(h agentuse.DeviceHarness) bool { return h.Harness == scope.harness && h.Available })
		})
		if _, err := scope.client.SetDeviceHarness(ctx, "", scope.device, scope.harness, true); err != nil {
			t.Fatal(err)
		}
		skill, err := scope.client.PublishAsset(ctx, "", "", 0, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(versionZIP(t, scope.id)))
		if err != nil || skill.WorkspaceID != scope.id {
			t.Fatal(skill, err)
		}
		agent, err := scope.client.CreateAgent(ctx, "", agentuse.CreateAgentRequest{AgentConfig: agentuse.AgentConfig{Name: "Same name", Assets: []agentuse.AssetRef{{AssetID: skill.ID, AssetVersion: skill.CurrentVersion}}, Manager: agentuse.AgentRuntime{DeviceID: scope.device, Harness: scope.harness}, Executors: []agentuse.AgentRuntime{{DeviceID: scope.device, Harness: scope.harness}}}})
		if err != nil {
			t.Fatal(err)
		}
		scope.agent = agent.ID
		created, err := scope.client.CreateConversation(ctx, "", agentuse.CreateConversationRequest{Title: "Workspace delivery"})
		if err != nil {
			t.Fatal(err)
		}
		scope.conversation = created.Conversation.ID
		attachment, err := scope.client.UploadAttachment(ctx, "", scope.conversation, "same.txt", strings.NewReader(scope.id))
		if err != nil {
			t.Fatal(err)
		}
		sent, err := scope.client.SendMessage(ctx, "", scope.conversation, agentuse.MessageRequest{Prompt: "multi:review", ToAgentIDs: []string{scope.agent}, AttachmentIDs: []string{attachment.ID}})
		if err != nil {
			t.Fatal(err)
		}
		scope.message = sent.Message.ID
	}
	entries, err := os.ReadDir(filepath.Join(home, ".agentuse", "credentials"))
	if err != nil || len(entries) != 2 || !strings.HasPrefix(entries[0].Name(), "http---") || !strings.HasPrefix(entries[1].Name(), "ws-") {
		t.Fatal(entries, err)
	}
	for _, scope := range workspaces {
		detail, err := scope.client.WaitMessageRuns(ctx, "", scope.conversation, scope.message, 50*time.Millisecond)
		if err != nil || len(detail.Runs) != 1 || detail.Runs[0].Status != "completed" || detail.Runs[0].WorkspaceID != scope.id {
			t.Fatal(detail, err)
		}
	}
	if _, err := legacy.GetConversation(ctx, "", workspaces[1].conversation); !agentuse.IsStatus(err, http.StatusNotFound) {
		t.Fatal(err)
	}
	if _, err := legacy.ResetDevice(ctx, "", workspaces[0].device); err != nil {
		t.Fatal(err)
	}
	devices, err := workspaces[1].client.ListDevices(ctx, "")
	if err != nil || len(devices) != 1 || devices[0].Status != "online" {
		t.Fatal(devices, err)
	}
}
