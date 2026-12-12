package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/agent"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

func TestVersionsPinQueuedInputAndPreserveHistoricalResources(t *testing.T) {
	s, u, d, a := runFixture(t)
	ctx := context.Background()
	files, e := file.NewLocal(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	s.ConfigureFiles(files)
	v1, e := s.AssetService.Upload(ctx, u, "", 0, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(skillZIP(t, "review", "first")), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	config := agentuse.AgentConfig{Name: a.Name, Instructions: "Agent v2", Assets: []agentuse.AssetRef{{AssetID: v1.ID, AssetVersion: v1.CurrentVersion}}, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: a.Manager.Harness, Model: "model-one"}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: a.Manager.Harness, Model: "model-one"}}}
	a, e = s.AgentService.PublishAgentVersion(ctx, u, a.ID, a.CurrentVersionID, config)
	if e != nil {
		t.Fatal(e)
	}
	another, e := s.AgentService.CreateConfiguredAgent(ctx, u.ID, "reviewer", agentuse.AgentVisibilityPrivate, agentuse.AgentConfig{Name: "Reviewer", Assets: config.Assets, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: a.Manager.Harness}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: a.Manager.Harness}}})
	if e != nil {
		t.Fatal(e)
	}
	ss, _, e := s.ConversationService.CreateConversation(ctx, u, "", "", "first", []string{a.ID}, nil, "", 0, nil)
	if e != nil {
		t.Fatal(e)
	}
	v2, e := s.AssetService.Upload(ctx, u, v1.ID, v1.CurrentVersion, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(skillZIP(t, "review", "second")), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	config.Instructions = "Agent v3"
	config.Assets = []agentuse.AssetRef{{AssetID: v2.ID, AssetVersion: v2.CurrentVersion}}
	next, e := s.AgentService.PublishAgentVersion(ctx, u, a.ID, a.CurrentVersionID, config)
	if e != nil || next.Version != 3 {
		t.Fatal(next, e)
	}
	agents, err := s.AgentService.ListAgents(ctx, u, nil)
	if err != nil || len(agents) != 2 || len(agents[0].Assets) != 1 || len(agents[1].Assets) != 1 ||
		agents[0].Assets[0].AssetVersion != v2.CurrentVersion || agents[1].Assets[0].AssetVersion != v1.CurrentVersion {
		t.Fatalf("expected each agent's own asset version, got %+v, %v", agents, err)
	}
	versions, err := s.AgentService.AgentVersions(ctx, u, a.ID)
	if err != nil || len(versions) != 3 || len(versions[0].Assets) != 1 || len(versions[1].Assets) != 1 ||
		versions[0].Assets[0].AssetVersion != v2.CurrentVersion || versions[1].Assets[0].AssetVersion != v1.CurrentVersion ||
		versions[2].Assets == nil || len(versions[2].Assets) != 0 {
		t.Fatalf("unexpected asset history: %+v, %v", versions, err)
	}
	if _, e = s.AgentService.PublishAgentVersion(ctx, u, a.ID, a.CurrentVersionID, config); !errors.Is(e, agent.ErrConflict) {
		t.Fatal("stale base accepted", e)
	}
	unchanged, e := s.AgentService.PublishAgentVersion(ctx, u, a.ID, next.CurrentVersionID, config)
	if e != nil || unchanged.CurrentVersionID != next.CurrentVersionID {
		t.Fatal("no-op published a version", e)
	}
	p, e := s.RunService.DispatchMessage(ctx, d)
	if e != nil || p.AgentVersionID != a.CurrentVersionID {
		t.Fatalf("queued input changed: %+v %v", p, e)
	}
	fixed, err := s.AgentService.GetAgentVersion(ctx, u, p.AgentID, p.AgentVersionID)
	if err != nil || fixed.Instructions != "Agent v2" || fixed.Manager.Model != "model-one" || len(fixed.Assets) != 1 || fixed.Assets[0].AssetVersion != v1.CurrentVersion {
		t.Fatal("fixed configuration changed", fixed, err)
	}
	frame, _ := json.Marshal(protocol.DeliveryFrame(p))
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(frame, &fields)
	for _, key := range []string{"assets", "skills", "config", "agent_instructions", "prompt_id", "task_id"} {
		if _, exists := fields[key]; exists {
			t.Fatalf("inline configuration/identity retained: %s", key)
		}
	}
	runID := uuid.NewString()
	reportNative(t, s, d, p, "native-v2", 1, acceptedEvent(runID, "input1", p.Content))
	if _, e = s.ConversationService.SendMessage(ctx, u, ss.ID, "next", []string{a.ID}, nil, nil, ""); e != nil {
		t.Fatal(e)
	}
	p2, e := s.RunService.DispatchMessage(ctx, d)
	if e != nil || p2.AgentVersionID != a.CurrentVersionID {
		t.Fatal("existing conversation lost its version", p2, e)
	}
	fresh, _, e := s.ConversationService.CreateConversation(ctx, u, "", "", "new thread", []string{a.ID}, nil, "", 0, nil)
	if e != nil {
		t.Fatal(e)
	}
	p2, e = s.RunService.DispatchMessage(ctx, d, protocol.Message{ActiveStreams: []protocol.StreamRef{
		{ConversationID: fresh.ID, AgentID: a.ID, AgentVersionID: next.CurrentVersionID},
	}})
	if e != nil || p2.AgentVersionID != next.CurrentVersionID {
		t.Fatal("new conversation missed the current version", p2, e)
	}
	bad := acceptedEvent(uuid.NewString(), "input2", p2.Content)
	raw, _ := json.Marshal(bad)
	envelope := protocol.ClientEvent{ConversationID: p2.ConversationID, AgentID: p2.AgentID, AgentVersionID: p2.AgentVersionID, Revision: "client-revision", SessionID: "native-v2", Seq: 2, MessageID: p2.MessageID, Event: raw}
	if e = s.ConversationService.ReportClientEvent(ctx, d.ID, envelope); e == nil {
		t.Fatal("cross-version native session reuse accepted")
	}
	if e = s.AssetService.Delete(ctx, u, v1.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AssetService.AssignedVersion(ctx, a.CurrentVersionID, v1.ID, v1.CurrentVersion); e != nil {
		t.Fatal("historical package disappeared", e)
	}
	if _, e = s.AgentService.PublishAgentVersion(ctx, u, another.ID, another.CurrentVersionID, agentuse.AgentConfig{Name: "Renamed", Assets: []agentuse.AssetRef{{AssetID: v1.ID, AssetVersion: v1.CurrentVersion}}, Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: a.Manager.Harness}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: a.Manager.Harness}}}); e == nil {
		t.Fatal("deleted skill selected for new publication")
	}
	if e = s.AgentService.DeleteAgent(ctx, u, a.ID); e != nil {
		t.Fatal(e)
	}
	old, e := s.AgentService.GetAgentVersion(ctx, u, a.ID, a.CurrentVersionID)
	if e != nil || old.Instructions != "Agent v2" {
		t.Fatal(old, e)
	}
	if _, e = s.AgentService.GetAgent(ctx, u, a.ID); !errors.Is(e, database.ErrNotFound) {
		t.Fatal("soft-deleted agent remains selectable", e)
	}
}

func TestAgentAssetBindingValidation(t *testing.T) {
	s, u, _, a := runFixture(t)
	ctx := context.Background()
	store, err := file.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.ConfigureFiles(store)
	upload := func(kind string, data []byte) agentuse.AssetRef {
		t.Helper()
		asset, err := s.AssetService.Upload(ctx, u, "", 0, agentuse.AssetUpload{Kind: kind, Filename: "data"}, bytes.NewReader(data), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		return agentuse.AssetRef{AssetID: asset.ID, AssetVersion: 1}
	}
	first := upload("skill", skillZIP(t, "review", "first"))
	second := upload("skill", skillZIP(t, "review", "second"))
	db := upload("database", []byte(`{"driver":"postgres","host":"localhost","port":5432,"database":"app"}`))
	repo := upload("repository", []byte(`{"url":"https://git.example.com/test.git"}`))
	doc := upload("file", []byte("doc"))
	publish := func(refs ...agentuse.AssetRef) (agentuse.Agent, error) {
		return s.AgentService.PublishAgentVersion(ctx, u, a.ID, a.CurrentVersionID, agentuse.AgentConfig{Name: a.Name, Manager: *a.Manager, Executors: a.Executors, Assets: refs})
	}
	for _, refs := range [][]agentuse.AssetRef{{first, second}, {doc, doc}, {{AssetID: repo.AssetID, AssetVersion: 2}}, {{AssetID: db.AssetID, AssetVersion: 0}}} {
		if _, err := publish(refs...); err == nil {
			t.Fatalf("accepted invalid bindings: %+v", refs)
		}
	}
	pins := []agentuse.AssetRef{repo, doc, first, db}
	updated, err := publish(pins...)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentService.GetAgentVersion(ctx, u, a.ID, updated.CurrentVersionID)
	if err != nil || !slices.Equal(got.Assets, pins) {
		t.Fatal(got.Assets, err)
	}
}
