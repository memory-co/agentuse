package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestWorkspaceAgentVisibilityAndExecution(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	bobUser, bobToken := f.e.user("bob", sdk.RoleUser)
	_, adminToken := f.e.user("admin", sdk.RoleAdmin)
	alice := sdk.New(f.e.ts.URL, f.token)
	bob := sdk.New(f.e.ts.URL, bobToken)
	admin := sdk.New(f.e.ts.URL, adminToken)
	thread, err := bob.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: sdk.ConversationModeCollaborative})
	if err != nil {
		t.Fatal(err)
	}
	message := sdk.MessageRequest{Prompt: "Run on the workspace Agent", ToAgentIDs: []string{f.agent}}
	agentPath := "/api/agents/" + f.agent
	threadPath := "/api/conversations/" + thread.Conversation.ID
	status := func(token, method, path string, body any, want int) {
		t.Helper()
		if got := f.e.code(token, method, path, body); got != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, got, want)
		}
	}
	private, err := alice.GetAgent(ctx, "", f.agent)
	if err != nil || private.Visibility != sdk.AgentVisibilityPrivate {
		t.Fatal("new agents must default to private", private, err)
	}
	managed, err := alice.PublishAgentVersion(ctx, "", f.agent, sdk.PublishAgentVersionRequest{
		BaseVersionID: private.CurrentVersionID,
		AgentConfig:   sdk.AgentConfig{Name: private.Name, Instructions: "Owner configuration", Manager: sdk.AgentRuntime{DeviceID: f.d.ID, Harness: private.Manager.Harness}, Executors: []sdk.AgentRuntime{{DeviceID: f.d.ID, Harness: private.Manager.Harness}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	status(bobToken, "GET", agentPath, nil, 404)
	status(bobToken, "POST", threadPath+"/messages", message, 404)
	status(f.token, "PATCH", agentPath+"/visibility", sdk.UpdateAgentVisibilityRequest{Visibility: "public"}, 400)
	otherBrowser, stop := f.e.st.BrowserChanges.SubscribeWorkspace("other", "bob", false)
	defer stop()
	memberBrowser, stop := f.e.st.BrowserChanges.Subscribe("bob", false)
	defer stop()
	if err = alice.UpdateAgentVisibility(ctx, "", f.agent, sdk.AgentVisibilityWorkspace); err != nil {
		t.Fatal(err)
	}
	if changes := memberBrowser.Drain(); len(changes) != 1 || changes[0].ID != f.agent || len(otherBrowser.Drain()) != 0 {
		t.Fatal("sharing did not invalidate only the workspace listing", changes)
	}
	agents, err := bob.ListAgents(ctx, "")
	if err != nil || len(agents) != 1 || agents[0].ID != f.agent || agents[0].Visibility != sdk.AgentVisibilityWorkspace || agents[0].CurrentVersionID != managed.ID || agents[0].Instructions != "" || agents[0].Manager != nil || len(agents[0].Executors) != 0 {
		t.Fatal("wrong shared Agent projection", agents, err)
	}
	worker, err := alice.CreateAgent(ctx, "", sdk.CreateAgentRequest{Visibility: sdk.AgentVisibilityWorkspace, AgentConfig: sdk.AgentConfig{Name: "Workspace worker", Manager: sdk.AgentRuntime{DeviceID: f.d.ID, Harness: private.Manager.Harness}, Executors: []sdk.AgentRuntime{{DeviceID: f.d.ID, Harness: private.Manager.Harness}}}})
	if err != nil || worker.Visibility != sdk.AgentVisibilityWorkspace {
		t.Fatal("explicit sharing during creation failed", worker, err)
	}
	bobDevice := f.e.deviceWith(bobUser, "claude")
	bobPrivate, err := bob.CreateAgent(ctx, "", sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Bob's private Agent", Manager: sdk.AgentRuntime{DeviceID: bobDevice.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: bobDevice.ID, Harness: "claude"}}}})
	if err != nil {
		t.Fatal(err)
	}
	status(bobToken, "GET", agentPath, nil, 200)
	status(bobToken, "GET", agentPath+"/versions", nil, 404)
	status(bobToken, "GET", agentPath+"/versions/"+managed.ID, nil, 404)
	status(bobToken, "POST", agentPath+"/versions", sdk.PublishAgentVersionRequest{BaseVersionID: managed.ID}, 404)
	status(bobToken, "PATCH", agentPath+"/visibility", sdk.UpdateAgentVisibilityRequest{Visibility: sdk.AgentVisibilityPrivate}, 404)
	status(bobToken, "DELETE", agentPath, nil, 404)
	status(f.token, "GET", threadPath, nil, 200)

	other, err := admin.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Other workspace"})
	if err != nil {
		t.Fatal(err)
	}
	outside := admin.WithWorkspace(other.ID)
	if _, err := outside.RecentAgentRuns(ctx, "", f.agent); !sdk.IsStatus(err, 404) {
		t.Fatal("cross-workspace agent runs", err)
	}
	if _, err := outside.GetConversation(ctx, "", thread.Conversation.ID); !sdk.IsStatus(err, 404) {
		t.Fatal("cross-workspace conversation", err)
	}
	if _, err := outside.GetAgent(ctx, "", f.agent); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("agent was visible in another workspace", err)
	}
	if _, err := outside.CreateConversation(ctx, "", sdk.CreateConversationRequest{Prompt: message.Prompt, ToAgentIDs: message.ToAgentIDs}); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("agent accepted another workspace's conversation", err)
	}
	status(bobToken, "POST", threadPath+"/messages", message, 201)
	input, err := f.e.st.RunService.DispatchMessage(ctx, f.d)
	if err != nil || input.ConversationID != thread.Conversation.ID || input.AgentVersionID != managed.ID || input.Access == nil {
		t.Fatal("shared Agent did not dispatch to its device", input, err)
	}
	credential := input.Access.Token
	status(credential, "GET", threadPath, nil, 200)
	status(credential, "GET", agentPath+"/versions/"+managed.ID, nil, 200)
	status(credential, "GET", "/api/conversations/"+f.conversation.ID, nil, 403)
	runID := uuid.NewString()
	report := func(seq int64, event any) {
		t.Helper()
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{
			AccessToken: credential, ConversationID: input.ConversationID, SessionID: "shared-session", AgentID: f.agent,
			AgentVersionID: input.AgentVersionID, MessageID: input.MessageID, Seq: seq, Event: raw,
		}); err != nil {
			t.Fatal(err)
		}
	}
	report(1, map[string]any{"type": "accepted", "run_id": runID, "input_id": "shared-input", "text": input.Content})
	coordinator := sdk.New(f.e.ts.URL, credential)
	available, err := coordinator.ListAgents(ctx, "")
	if err != nil || len(available) != 2 {
		t.Fatal("shared coordinator should only see workspace agents", available, err)
	}
	child := sdk.CreateConversationRequest{ParentConversationID: input.ConversationID, Prompt: "Delegate", ToAgentIDs: []string{bobPrivate.ID}}
	status(credential, "POST", "/api/conversations", child, 400)
	child.ToAgentIDs = nil
	child.Executor = 1
	status(credential, "POST", "/api/conversations", child, 201)
	memberBrowser.Drain()
	if err = alice.UpdateAgentVisibility(ctx, "", f.agent, sdk.AgentVisibilityPrivate); err != nil {
		t.Fatal(err)
	}
	if changes := memberBrowser.Drain(); len(changes) != 1 || changes[0].ID != f.agent {
		t.Fatal("revocation did not invalidate the listing", changes)
	}
	status(bobToken, "GET", agentPath, nil, 404)
	status(bobToken, "POST", threadPath+"/messages", message, 404)
	report(2, map[string]any{"type": "result", "run_id": runID, "input_ids": []string{"shared-input"}, "status": "completed", "output": "Shared Agent reply"})
	detail, err := bob.GetConversation(ctx, "", input.ConversationID)
	if err != nil || len(detail.Messages) != 2 || detail.Messages[1].Content != "Shared Agent reply" || detail.Messages[1].AuthorAgentID != f.agent {
		t.Fatal("result missing from the caller's conversation", detail, err)
	}
}

func TestAgentFiltersRespectConfigVisibility(t *testing.T) {
	e := newEnv(t, Config{})
	owner, token := e.user("creator", sdk.RoleUser)
	other, otherToken := e.user("reader", sdk.RoleUser)
	_, adminToken := e.user("admin", sdk.RoleAdmin)
	device := e.deviceWith(owner, "codex", "claude")
	otherDevice := e.deviceWith(other, "codex")
	const path = "/api/workspaces/default/agents"
	create := func(token, name, deviceID, manager, executor string, visibility sdk.AgentVisibility) {
		t.Helper()
		body := sdk.CreateAgentRequest{ID: name, Visibility: visibility, AgentConfig: sdk.AgentConfig{
			Name: name, Manager: sdk.AgentRuntime{DeviceID: deviceID, Harness: manager},
			Executors: []sdk.AgentRuntime{{DeviceID: deviceID, Harness: executor}},
		}}
		if status := e.code(token, "POST", path, body); status != http.StatusCreated {
			t.Fatalf("create %s = %d", name, status)
		}
	}
	create(token, "alpha", device.ID, "claude", "codex", sdk.AgentVisibilityWorkspace)
	create(token, "beta", device.ID, "codex", "codex", sdk.AgentVisibilityPrivate)
	create(otherToken, "gamma", otherDevice.ID, "codex", "codex", sdk.AgentVisibilityWorkspace)
	assertList := func(token string, filters sdk.AgentFilterGroups, want ...string) {
		t.Helper()
		raw, err := json.Marshal(filters)
		if err != nil {
			t.Fatal(err)
		}
		var rows []sdk.Agent
		status := e.req(token, "GET", path+"?filters="+url.QueryEscape(string(raw)), nil, &rows).StatusCode
		var got []string
		for _, row := range rows {
			got = append(got, row.ID)
		}
		if status != 200 || !slices.Equal(got, want) {
			t.Fatalf("%s = %d %v, want 200 %v", raw, status, got, want)
		}
	}
	byOwner := sdk.AgentFilterCondition{Field: "user_id", Value: owner.ID}
	private := sdk.AgentFilterCondition{Field: "visibility", Value: "private"}
	codex := sdk.AgentFilterCondition{Field: "harness", Value: "codex"}
	claude := sdk.AgentFilterCondition{Field: "harness", Value: "claude"}
	assertList(otherToken, sdk.AgentFilterGroups{}, "alpha", "gamma")
	assertList(otherToken, sdk.AgentFilterGroups{{byOwner}}, "alpha")
	assertList(otherToken, sdk.AgentFilterGroups{{codex}}, "gamma")
	assertList(otherToken, sdk.AgentFilterGroups{{claude}, {private}})
	assertList(token, sdk.AgentFilterGroups{{codex, claude}}, "alpha")
	assertList(adminToken, sdk.AgentFilterGroups{{byOwner, private}, {claude}}, "alpha", "beta")
	assertList(adminToken, sdk.AgentFilterGroups{{codex}}, "alpha", "beta", "gamma")
	assertList(token, sdk.AgentFilterGroups{{byOwner, private}, {{Field: "user_id", Value: other.ID}}}, "beta", "gamma")
	for _, raw := range []string{
		"null", "{}", "[[]]", `[[{"field":"status","value":"open"}]]`,
		`[[{"field":"user_id","value":"$me"}]]`, `[[{"field":"visibility","value":"all"}]]`,
		`[[{"field":"harness","value":""}]]`,
	} {
		if code := e.code(token, "GET", path+"?filters="+url.QueryEscape(raw), nil); code != 400 {
			t.Errorf("invalid filters %s = %d", raw, code)
		}
	}
}
