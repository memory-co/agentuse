package test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	clientservice "github.com/memory-co/agentuse/server/internal/service/client"
)

func TestAgents(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	alice, _, _, _ := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", agentuse.RoleUser)
	bob, _, _, _ := s.UserService.CreateUser(ctx, "", "bob", "bob@example.test", agentuse.RoleUser)
	laptop := registered(t, s, alice, "laptop", "claude")
	desktop := registered(t, s, alice, "desktop", "codex")
	bobPC := registered(t, s, bob, "bob-pc", "claude", "codex")

	ag, err := s.AgentService.CreateAgent(ctx, alice.ID, "coder", "写代码", laptop.ID, "claude", "")
	if err != nil || ag.ID != "coder" {
		t.Fatalf("create: %v %+v", err, ag)
	}
	if _, err := s.AgentService.CreateAgent(ctx, alice.ID, "", "写代码", desktop.ID, "codex", ""); err == nil || !strings.Contains(err.Error(), "已经有") {
		t.Fatal("duplicate name should fail")
	}
	// 运行时只能是自己的 device、上报过的 harness
	if _, err := s.AgentService.CreateAgent(ctx, alice.ID, "", "x", laptop.ID, "codex", ""); err == nil {
		t.Fatal("harness not on this device should fail")
	}
	if _, err := s.AgentService.CreateAgent(ctx, alice.ID, "", "x", bobPC.ID, "claude", ""); err == nil {
		t.Fatal("someone else's device should fail")
	}
	// id 全局唯一：别人也不能再用
	if _, err := s.AgentService.CreateAgent(ctx, bob.ID, "coder", "别的", bobPC.ID, "codex", ""); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("duplicate id across users: %v", err)
	}
	if _, err := s.AgentService.CreateAgent(ctx, bob.ID, "Bad ID", "x", bobPC.ID, "codex", ""); err == nil {
		t.Fatal("bad id should fail")
	}
	if b, err := s.AgentService.CreateAgent(ctx, bob.ID, "", "写代码", bobPC.ID, "codex", ""); err != nil || !strings.HasPrefix(b.ID, "ag_") {
		t.Fatalf("same name for another user / generated id: %v %+v", err, b)
	}
	// Only the owner may publish a full immutable configuration.
	config := agentuse.AgentConfig{Name: ag.Name, Manager: agentuse.AgentRuntime{DeviceID: desktop.ID, Harness: "codex"}, Executors: []agentuse.AgentRuntime{{DeviceID: desktop.ID, Harness: "codex"}}}
	if _, err := s.AgentService.PublishAgentVersion(ctx, bob, ag.ID, ag.CurrentVersionID, config); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("bob publish: %v", err)
	}
	old := ag.CurrentVersionID
	if ag, err = s.AgentService.PublishAgentVersion(ctx, alice, ag.ID, old, config); err != nil || ag.Manager.DeviceID != desktop.ID || ag.Manager.Harness != "codex" || ag.Version != 2 {
		t.Fatalf("switch runtime: %v %+v", err, ag)
	}
	previous, err := s.AgentService.GetAgentVersion(ctx, alice, ag.ID, old)
	if err != nil || previous.Manager.DeviceID != laptop.ID || previous.Manager.Harness != "claude" {
		t.Fatalf("old version changed: %+v %v", previous, err)
	}
	config.Manager.Harness = "claude"
	if _, err := s.AgentService.PublishAgentVersion(ctx, alice, ag.ID, ag.CurrentVersionID, config); err == nil {
		t.Fatal("unreported harness accepted")
	}
	s.ClientService.DeviceConnected(ctx, desktop, []clientservice.ReportedHarness{{Name: "codex"}, {Name: "mine"}})
	config.Manager.Harness = "mine"
	if _, err := s.AgentService.PublishAgentVersion(ctx, alice, ag.ID, ag.CurrentVersionID, config); err != nil {
		t.Fatal(err)
	}

	// Soft deletion retains immutable history.
	if err := s.AgentService.DeleteAgent(ctx, bob, ag.ID); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("bob delete: %v", err)
	}
	if err := s.AgentService.DeleteAgent(ctx, alice, ag.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSingleConversationKeepsSelectedExecutorWhenDevicesReconnect(t *testing.T) {
	s, owner, manager, a := runFixture(t)
	ctx := context.Background()
	offline := registered(t, s, owner, "offline executor", "codex")
	online := registered(t, s, owner, "online executor", "claude")
	if err := s.ClientService.DeviceDisconnected(ctx, offline.ID); err != nil {
		t.Fatal(err)
	}
	config := agentuse.AgentConfig{
		Name: a.Name, Manager: *a.Manager,
		Executors: []agentuse.AgentRuntime{
			{DeviceID: offline.ID, Harness: "codex", Model: "offline-model"},
			{DeviceID: online.ID, Harness: "claude", Model: "online-model"},
		},
	}
	a, err := s.AgentService.PublishAgentVersion(ctx, owner, a.ID, a.CurrentVersionID, config)
	if err != nil {
		t.Fatal(err)
	}
	thread, _, err := s.ConversationService.CreateConversation(ctx, owner, "", "", "first", []string{a.ID}, nil, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RunService.DispatchMessage(ctx, manager); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("single conversation used the manager", err)
	}
	first, err := s.RunService.DispatchMessage(ctx, online)
	if err != nil || first.Harness != "claude" || first.Model != "online-model" || first.ConversationID != thread.ID {
		t.Fatal("message missed the only online executor", first, err)
	}
	reportNative(t, s, online, first, "pinned", 1, acceptedEvent(uuid.NewString(), "first", first.Content))
	if err = s.ClientService.DeviceDisconnected(ctx, online.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClientService.DeviceConnected(ctx, offline, []clientservice.ReportedHarness{{Name: "codex"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConversationService.SendMessage(ctx, owner, thread.ID, "second", []string{a.ID}, nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RunService.DispatchMessage(ctx, offline); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("an existing conversation switched devices", err)
	}
	if _, err = s.ClientService.DeviceConnected(ctx, online, []clientservice.ReportedHarness{{Name: "claude"}}); err != nil {
		t.Fatal(err)
	}
	second, err := s.RunService.DispatchMessage(ctx, online)
	if err != nil || second.Harness != first.Harness || second.Model != first.Model || second.AgentVersionID != first.AgentVersionID {
		t.Fatal("the same execution binding did not resume", second, err)
	}
}

func TestAgentAvatarVersions(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	owner, _, _, _ := s.UserService.CreateUser(ctx, "", "alice", "alice@example.test", agentuse.RoleUser)
	device := registered(t, s, owner, "laptop", "claude")
	runtime := agentuse.AgentRuntime{DeviceID: device.ID, Harness: "claude"}
	config := agentuse.AgentConfig{Name: "Bot", Avatar: "🚀", Manager: runtime, Executors: []agentuse.AgentRuntime{runtime}}
	agent, err := s.AgentService.CreateConfiguredAgent(ctx, owner.ID, "bot", config)
	if err != nil || agent.Avatar != config.Avatar {
		t.Fatalf("create with avatar: %+v, %v", agent, err)
	}
	config.Avatar = "https://example.org/avatar.png"
	if _, err = s.AgentService.PublishAgentVersion(ctx, owner, agent.ID, agent.CurrentVersionID, config); err == nil {
		t.Fatal("accepted remote image")
	}
	for _, avatar := range []string{"👩🏽‍💻", ""} {
		config.Avatar = avatar
		agent, err = s.AgentService.PublishAgentVersion(ctx, owner, agent.ID, agent.CurrentVersionID, config)
		if err != nil || agent.Avatar != avatar {
			t.Fatalf("publish avatar: %+v, %v", agent, err)
		}
		detail, err := s.AgentService.GetAgent(ctx, owner, agent.ID)
		if err != nil || detail.Avatar != avatar {
			t.Fatalf("detail: %+v, %v", detail, err)
		}
		agents, err := s.AgentService.ListAgents(ctx, owner, nil)
		if err != nil || len(agents) != 1 || agents[0].Avatar != avatar {
			t.Fatalf("list: %+v, %v", agents, err)
		}
	}
	versions, err := s.AgentService.AgentVersions(ctx, owner, agent.ID)
	if err != nil || len(versions) != 3 || versions[0].Avatar != "" || versions[1].Avatar != "👩🏽‍💻" || versions[2].Avatar != "🚀" {
		t.Fatalf("history: %+v, %v", versions, err)
	}
}
