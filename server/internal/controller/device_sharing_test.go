package controller

import (
	"context"
	"errors"
	"net/http"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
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
	device := e.deviceWith(owner, "claude", "codex")
	devicePath := "/api/devices/" + device.ID
	checkStatus := func(token, method, path string, body any, want int) {
		t.Helper()
		if got := e.code(token, method, path, body); got != want {
			t.Fatalf("%s %s = %d, want %d", method, path, got, want)
		}
	}
	if device.Shared {
		t.Fatalf("default device access = %+v", device.AccessInfo)
	}
	checkStatus(ownerToken, "POST", "/api/devices", map[string]string{"visibility": "workspace"}, 400)
	checkStatus(ownerToken, "PUT", devicePath+"/access", sdk.ResourceAccess{Access: []sdk.AccessGrant{memberGrant("unknown", "public")}}, 400)
	config := sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Member Agent", Manager: sdk.AgentRuntime{DeviceID: device.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: device.ID, Harness: "claude"}}}}
	checkStatus(memberToken, "POST", "/api/agents", config, 400)
	if devices, err := memberAPI.ListDevices(ctx, ""); err != nil || len(devices) != 0 {
		t.Fatalf("member could see a private device: count=%d, err=%v", len(devices), err)
	}

	sub, stop := e.st.BrowserChanges.Subscribe(member.ID, false)
	defer stop()
	outside, stopOutside := e.st.BrowserChanges.SubscribeWorkspace("another-workspace", member.ID, false)
	defer stopOutside()
	shared, err := ownerAPI.CreateConfiguredDevice(ctx, "", sdk.CreateDeviceRequest{Access: namespaceUse()})
	if err != nil || shared.NamespaceRole != "user" || shared.SetupCommand == "" {
		t.Fatal("could not provision a shared device with registration command", err)
	}
	if err = ownerAPI.SetResourceAccess(ctx, "", "devices", device.ID, namespaceUse()); err != nil {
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
		if listed.ID == device.ID && (len(listed.Harnesses) != 2 || listed.Harnesses[0].Scope != sdk.HarnessPrivate) {
			t.Fatal("sharing device inventory changed runtime permissions")
		}
	}
	checkStatus(memberToken, "PUT", devicePath+"/access", sdk.ResourceAccess{Access: []sdk.AccessGrant{}}, 404)
	checkStatus(memberToken, "POST", devicePath+"/reset", nil, 404)
	checkStatus(memberToken, "POST", devicePath+"/upgrade", nil, 404)
	// Inventory visibility does not grant access to the local model catalog.
	checkStatus(memberToken, "GET", devicePath+"/harnesses/claude/models", nil, 404)
	checkStatus(ownerToken, "GET", devicePath+"/harnesses/claude/models", nil, 503)
	checkStatus(memberToken, "PUT", devicePath+"/harnesses/claude", harnessScopeBody{Scope: sdk.HarnessNamespace}, 404)
	checkStatus(memberToken, "DELETE", devicePath, nil, 404)

	checkStatus(memberToken, "POST", "/api/agents", config, 400)
	if _, err := adminAPI.SetDeviceHarnessScope(ctx, owner.ID, device.ID, "claude", sdk.HarnessNamespace); !sdk.IsStatus(err, http.StatusForbidden) {
		t.Fatal("admin could impersonate the device owner to share a runtime", err)
	}
	if _, err := ownerAPI.SetDeviceHarnessScope(ctx, "", device.ID, "claude", sdk.HarnessNamespace); err != nil {
		t.Fatal(err)
	}
	if changes := sub.Drain(); len(changes) != 1 || changes[0].ID != device.ID || len(outside.Drain()) != 0 {
		t.Fatal("runtime sharing notification", changes)
	}
	other, err := adminAPI.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Other workspace"})
	if err != nil {
		t.Fatal(err)
	}
	otherAPI := adminAPI.WithWorkspace(other.ID)
	if _, err := otherAPI.CreateAgent(ctx, "", config); !sdk.IsStatus(err, http.StatusBadRequest) {
		t.Fatal("another workspace could bind the device", err)
	}
	if _, err := otherAPI.ListRuntimeModels(ctx, "", device.ID, "claude"); !sdk.IsStatus(err, 404) {
		t.Fatal("cross-namespace model discovery", err)
	}
	if err := otherAPI.SetResourceAccess(ctx, "", "devices", device.ID, []sdk.AccessGrant{}); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("another workspace could change sharing", err)
	}
	if runtimes, err := otherAPI.ListRuntimeDevices(ctx, ""); err != nil || len(runtimes) != 0 {
		t.Fatal("cross-namespace runtimes", runtimes, err)
	}
	agent, err := memberAPI.CreateAgent(ctx, "", config)
	if err != nil {
		t.Fatal(err)
	}
	ownSharedAgent, err := ownerAPI.CreateAgent(ctx, "", sdk.CreateAgentRequest{Access: namespaceUse(), AgentConfig: sdk.AgentConfig{Name: "Owner Agent", Manager: sdk.AgentRuntime{DeviceID: device.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: device.ID, Harness: "claude"}}}})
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
	if err := adminAPI.SetResourceAccess(ctx, "", "devices", device.ID, []sdk.AccessGrant{}); err != nil {
		t.Fatal(err)
	}
	if changes := sub.Drain(); len(changes) != 1 || changes[0].ID != device.ID {
		t.Fatal("revocation should refresh member device lists", changes)
	}
	// A shared installation can be selected without access to the host inventory.
	checkStatus(memberToken, "GET", devicePath, nil, 404)
	// Shared Claude passes authorization, but this fixture has no active socket.
	checkStatus(memberToken, "GET", devicePath+"/harnesses/claude/models", nil, 503)
	checkStatus(memberToken, "GET", devicePath+"/harnesses/codex/models", nil, 404)
	runtimes, err := memberAPI.ListRuntimeDevices(ctx, "")
	if err != nil || len(runtimes) != 1 || runtimes[0].ID != device.ID || len(runtimes[0].Harnesses) != 1 || runtimes[0].Harnesses[0] != (sdk.RuntimeHarness{Harness: "claude", Available: true, Scope: sdk.HarnessNamespace}) {
		t.Fatal("runtime picker", runtimes, err)
	}
	var raw []map[string]any
	if r := e.req(memberToken, "GET", "/api/devices/runtimes", nil, &raw); r.StatusCode != 200 || len(raw) != 1 || len(raw[0]) != 5 {
		t.Fatal("unexpected host data in runtime picker", raw)
	}
	if _, err := ownerAPI.SetDeviceHarnessScope(ctx, "", device.ID, "claude", sdk.HarnessPrivate); err != nil {
		t.Fatal(err)
	}
	if runtimes, err = memberAPI.ListRuntimeDevices(ctx, ""); err != nil || len(runtimes) != 0 {
		t.Fatal("revocation did not remove runtime", runtimes, err)
	}
	if _, err = e.st.RunService.DispatchMessage(ctx, device); !errors.Is(err, database.ErrNotFound) {
		t.Fatal("revoked runtime still dispatched", err)
	}
	threadPath := "/api/conversations/" + thread.Conversation.ID
	checkStatus(memberToken, "POST", threadPath+"/messages", sdk.MessageRequest{Prompt: "Blocked", ToAgentIDs: []string{agent.ID}}, 400)
	if _, err := ownerAPI.SetDeviceHarnessScope(ctx, "", device.ID, "claude", sdk.HarnessNamespace); err != nil {
		t.Fatal(err)
	}
	input, err := e.st.RunService.DispatchMessage(ctx, device)
	if err != nil || input.AgentID != agent.ID || input.ConversationID != thread.Conversation.ID || input.Access == nil {
		t.Fatal("re-sharing did not release queued work", err)
	}
	checkStatus(input.Access.Token, "GET", threadPath, nil, 200)
	checkStatus(ownerToken, "GET", threadPath, nil, 200)
	if _, err := ownerAPI.SetDeviceHarnessScope(ctx, "", device.ID, "claude", sdk.HarnessPrivate); err != nil {
		t.Fatal(err)
	}
	checkStatus(memberToken, "POST", threadPath+"/messages", sdk.MessageRequest{Prompt: "Shared Agent", ToAgentIDs: []string{ownSharedAgent.ID}}, 201)
}
