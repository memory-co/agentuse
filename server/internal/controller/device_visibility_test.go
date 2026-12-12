package controller

import (
	"context"
	"net/http"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestSharedDeviceCanHostOtherMembersAgents(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, Config{})
	owner, ownerToken := e.user("owner", sdk.RoleUser)
	member, memberToken := e.user("member", sdk.RoleUser)
	_, adminToken := e.user("admin", sdk.RoleAdmin)
	ownerAPI := sdk.New(e.ts.URL, ownerToken)
	memberAPI := sdk.New(e.ts.URL, memberToken)
	adminAPI := sdk.New(e.ts.URL, adminToken)
	device := e.deviceWith(owner, "claude")
	devicePath := "/api/devices/" + device.ID
	checkStatus := func(token, method, path string, body any, want int) {
		t.Helper()
		if got := e.code(token, method, path, body); got != want {
			t.Fatalf("%s %s = %d, want %d", method, path, got, want)
		}
	}
	if device.Visibility != sdk.DeviceVisibilityPrivate {
		t.Fatalf("default device visibility = %q", device.Visibility)
	}
	checkStatus(ownerToken, "POST", "/api/devices", sdk.CreateDeviceRequest{Visibility: "public"}, 400)
	checkStatus(ownerToken, "PATCH", devicePath+"/visibility", sdk.UpdateDeviceVisibilityRequest{Visibility: "public"}, 400)
	config := sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Member Agent", Manager: sdk.AgentRuntime{DeviceID: device.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: device.ID, Harness: "claude"}}}}
	checkStatus(memberToken, "POST", "/api/agents", config, 400)
	if devices, err := memberAPI.ListDevices(ctx, ""); err != nil || len(devices) != 0 {
		t.Fatalf("member could see a private device: count=%d, err=%v", len(devices), err)
	}

	sub, stop := e.st.BrowserChanges.Subscribe(member.ID, false)
	defer stop()
	outside, stopOutside := e.st.BrowserChanges.SubscribeWorkspace("another-workspace", member.ID, false)
	defer stopOutside()
	shared, err := ownerAPI.CreateConfiguredDevice(ctx, "", sdk.CreateDeviceRequest{Visibility: sdk.DeviceVisibilityWorkspace})
	if err != nil || shared.Visibility != sdk.DeviceVisibilityWorkspace || shared.SetupCommand == "" {
		t.Fatal("could not provision a shared device with registration command", err)
	}
	if err = ownerAPI.UpdateDeviceVisibility(ctx, "", device.ID, sdk.DeviceVisibilityWorkspace); err != nil {
		t.Fatal(err)
	}
	if changes := sub.Drain(); len(changes) != 2 || len(outside.Drain()) != 0 {
		t.Fatal("sharing should refresh device lists within the workspace", changes)
	}
	devices, err := memberAPI.ListDevices(ctx, "")
	if err != nil || len(devices) != 2 {
		t.Fatalf("shared device list: count=%d, err=%v", len(devices), err)
	}
	for _, listed := range devices {
		if listed.SetupToken != "" || listed.SetupCommand != "" || listed.SetupServerPin != "" {
			t.Fatal("shared device list returned registration credentials")
		}
		if listed.ID == device.ID && (len(listed.Harnesses) != 1 || !listed.Harnesses[0].Enabled) {
			t.Fatal("shared device list is missing the enabled harness")
		}
	}
	checkStatus(memberToken, "PATCH", devicePath+"/visibility", sdk.UpdateDeviceVisibilityRequest{Visibility: sdk.DeviceVisibilityPrivate}, 404)
	checkStatus(memberToken, "POST", devicePath+"/reset", nil, 404)
	checkStatus(memberToken, "POST", devicePath+"/upgrade", nil, 404)
	checkStatus(memberToken, "PUT", devicePath+"/harnesses/claude", toggleHarnessBody{Enabled: false}, 404)
	checkStatus(memberToken, "DELETE", devicePath, nil, 404)

	other, err := adminAPI.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Other workspace"})
	if err != nil {
		t.Fatal(err)
	}
	otherAPI := adminAPI.WithWorkspace(other.ID)
	if _, err := otherAPI.CreateAgent(ctx, "", config); !sdk.IsStatus(err, http.StatusBadRequest) {
		t.Fatal("another workspace could bind the device", err)
	}
	if err := otherAPI.UpdateDeviceVisibility(ctx, "", device.ID, sdk.DeviceVisibilityPrivate); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("another workspace could change visibility", err)
	}
	agent, err := memberAPI.CreateAgent(ctx, "", config)
	if err != nil {
		t.Fatal(err)
	}
	ownSharedAgent, err := ownerAPI.CreateAgent(ctx, "", sdk.CreateAgentRequest{Visibility: sdk.AgentVisibilityWorkspace, AgentConfig: sdk.AgentConfig{Name: "Owner Agent", Manager: sdk.AgentRuntime{DeviceID: device.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: device.ID, Harness: "claude"}}}})
	if err != nil {
		t.Fatal(err)
	}
	thread, err := memberAPI.CreateConversation(ctx, "", sdk.CreateConversationRequest{
		Prompt: "Queued while shared", ToAgentIDs: []string{agent.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	sub.Drain()
	if err := adminAPI.UpdateDeviceVisibility(ctx, "", device.ID, sdk.DeviceVisibilityPrivate); err != nil {
		t.Fatal(err)
	}
	if changes := sub.Drain(); len(changes) != 1 || changes[0].ID != device.ID {
		t.Fatal("revocation should refresh member device lists", changes)
	}
	threadPath := "/api/conversations/" + thread.Conversation.ID
	checkStatus(memberToken, "POST", threadPath+"/messages", sdk.MessageRequest{Prompt: "Blocked", ToAgentIDs: []string{agent.ID}}, 400)
	input, err := e.st.RunService.DispatchMessage(ctx, device)
	if err != nil || input.AgentID != agent.ID || input.ConversationID != thread.Conversation.ID || input.Access == nil {
		t.Fatal("task queued before revocation did not dispatch to the device", err)
	}
	checkStatus(input.Access.Token, "GET", threadPath, nil, 200)
	checkStatus(ownerToken, "GET", threadPath, nil, 200)
	checkStatus(memberToken, "POST", threadPath+"/messages", sdk.MessageRequest{Prompt: "Shared Agent", ToAgentIDs: []string{ownSharedAgent.ID}}, 201)
}
