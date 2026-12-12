package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func memberGrant(name, role string) sdk.AccessGrant {
	return sdk.AccessGrant{Subject: sdk.AccessSubject{Kind: "User", Name: name}, Role: role}
}

func TestResourceAccessAgent(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	bob, bToken := f.e.user("bob", sdk.RoleUser)
	admin, aToken := f.e.user("admin", sdk.RoleAdmin)
	alice := sdk.New(f.e.ts.URL, f.token)
	member := sdk.New(f.e.ts.URL, bToken)
	manager := sdk.New(f.e.ts.URL, aToken)
	agentPath := "/api/agents/" + f.agent
	grant := func(gs ...sdk.AccessGrant) {
		t.Helper()
		if err := alice.SetResourceAccess(ctx, "", "agents", f.agent, gs); err != nil {
			t.Fatal(err)
		}
	}
	check := func(token, method, path string, data any, want int) {
		t.Helper()
		if code := f.e.code(token, method, path, data); code != want {
			t.Fatalf("%s %s = %d, want %d", method, path, code, want)
		}
	}
	view := memberGrant(bob.ID, "viewer")
	use := memberGrant(bob.ID, "user")
	editor := memberGrant(bob.ID, "editor")
	ns := sdk.AccessGrant{Subject: sdk.AccessSubject{Kind: "NamespaceMembers"}, Role: "viewer"}
	unrelated, stop := f.e.st.BrowserChanges.Subscribe("other-member", false)
	defer stop()
	recipient, stopRecipient := f.e.st.BrowserChanges.Subscribe(bob.ID, false)
	defer stopRecipient()
	grant(view)
	if len(unrelated.Drain()) != 0 || len(recipient.Drain()) != 1 {
		t.Fatal("incorrect audience for named grant")
	}
	if available, err := f.e.st.AgentService.ListUsableAgents(ctx, bob.ID, nil); err != nil || len(available) != 0 {
		t.Fatal("viewer listed as callable", available, err)
	}
	for _, tc := range []struct {
		value string
		count int
	}{{"private", 0}, {"shared", 1}, {"workspace", 0}} {
		rows, err := f.e.st.AgentService.ListAgents(ctx, bob, sdk.AgentFilterGroups{{{Field: "visibility", Value: tc.value}}})
		if err != nil || len(rows) != tc.count {
			t.Fatal("filter", tc.value, rows, err)
		}
	}
	got, err := member.ListAgents(ctx, "")
	if err != nil || len(got) != 1 || got[0].AccessRole != "viewer" || got[0].Manager != nil || !got[0].Shared {
		t.Fatal(got, err)
	}
	check(bToken, "GET", agentPath+"/access", nil, 404)
	check(bToken, "GET", agentPath+"/runs", nil, 404)
	check(bToken, "GET", agentPath+"/versions", nil, 404)
	thread, err := member.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: sdk.ConversationModeCollaborative})
	if err != nil {
		t.Fatal(err)
	}
	msgPath := "/api/conversations/" + thread.Conversation.ID + "/messages"
	msg := sdk.MessageRequest{Prompt: "test", ToAgentIDs: []string{f.agent}}
	check(bToken, "POST", msgPath, msg, 404)
	for _, invalid := range [][]sdk.AccessGrant{nil, {view, editor}, {memberGrant(f.u.ID, "user")}, {memberGrant("outside", "user")}, {memberGrant(bob.ID, "owner")}, {{Subject: sdk.AccessSubject{Kind: "NamespaceMembers", Name: "other"}, Role: "editor"}}} {
		check(f.token, "PUT", agentPath+"/access", sdk.ResourceAccess{Access: invalid}, 400)
	}
	if gs, err := manager.GetResourceAccess(ctx, "", "agents", f.agent); err != nil || !reflect.DeepEqual(gs, []sdk.AccessGrant{view}) {
		t.Fatal("invalid change replaced grants", gs, err)
	}
	grant(ns, use)
	if a, err := member.GetAgent(ctx, "", f.agent); err != nil || a.AccessRole != "user" || a.Manager != nil {
		t.Fatal(a, err)
	}
	check(bToken, "GET", agentPath+"/versions", nil, 404)
	check(bToken, "POST", msgPath, msg, 201)
	grant(editor)
	if available, err := f.e.st.AgentService.ListUsableAgents(ctx, bob.ID, nil); err != nil || len(available) != 1 || available[0].Manager != nil {
		t.Fatal("wrong execution projection", available, err)
	}
	if available, err := f.e.st.AgentService.ListUsableAgents(ctx, "", nil); err != nil || len(available) != 0 {
		t.Fatal("personal access delegated across devices", available, err)
	}
	a, err := member.GetAgent(ctx, "", f.agent)
	if err != nil || a.Manager == nil || a.AccessRole != "editor" {
		t.Fatal(a, err)
	}
	check(bToken, "PUT", agentPath+"/access", sdk.ResourceAccess{Access: []sdk.AccessGrant{}}, 404)
	check(bToken, "DELETE", agentPath, nil, 404)
	check(bToken, "PATCH", agentPath+"/visibility", sdk.UpdateAgentVisibilityRequest{Visibility: "workspace"}, 404)
	version, err := member.PublishAgentVersion(ctx, "", a.ID, sdk.PublishAgentVersionRequest{BaseVersionID: a.CurrentVersionID, AgentConfig: sdk.AgentConfig{Name: "Edited", Manager: *a.Manager, Executors: a.Executors}})
	if err != nil || version.Version != a.Version+1 {
		t.Fatal(version, err)
	}
	other, err := manager.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = manager.WithWorkspace(other.ID).GetResourceAccess(ctx, "", "agents", f.agent); !sdk.IsStatus(err, 404) {
		t.Fatal("cross-namespace", err)
	}
	recipient.Drain()
	if err = manager.SetResourceAccess(ctx, "", "agents", f.agent, []sdk.AccessGrant{}); err != nil {
		t.Fatal(err)
	}
	check(bToken, "GET", agentPath, nil, 404)
	check(bToken, "POST", msgPath, msg, 404)
	if len(recipient.Drain()) == 0 {
		t.Fatal("missing invalidation for a revoked user")
	}
	grant(use)
	for _, role := range []string{"", sdk.RoleUser} {
		if err = f.e.st.WorkspaceService.ChangeMember(ctx, "default", admin.ID, bob.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	if gs, err := alice.GetResourceAccess(ctx, "", "agents", f.agent); err != nil || gs == nil || len(gs) != 0 {
		t.Fatal("grant survived member removal", gs, err)
	}
}

func TestResourceAccessDeviceAndAsset(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	bob, token := f.e.user("bob", sdk.RoleUser)
	owner := sdk.New(f.e.ts.URL, f.token)
	member := sdk.New(f.e.ts.URL, token)
	r := sdk.AgentRuntime{DeviceID: f.d.ID, Harness: "claude"}
	agent := sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Worker", Manager: r, Executors: []sdk.AgentRuntime{r}}}
	grant := func(kind, id, role string) {
		t.Helper()
		if err := owner.SetResourceAccess(ctx, "", kind, id, []sdk.AccessGrant{memberGrant(bob.ID, role)}); err != nil {
			t.Fatal(err)
		}
	}
	grant("devices", f.d.ID, "viewer")
	if ds, err := member.ListDevices(ctx, ""); err != nil || len(ds) != 1 || ds[0].AccessRole != "viewer" || ds[0].SetupCommand != "" {
		t.Fatal(ds, err)
	}
	if _, err := member.CreateAgent(ctx, "", agent); err == nil {
		t.Fatal("viewer used device")
	}
	grant("devices", f.d.ID, "user")
	if _, err := member.CreateAgent(ctx, "", agent); err != nil {
		t.Fatal(err)
	}
	if _, err := member.SetDeviceHarness(ctx, "", f.d.ID, "claude", false); err == nil {
		t.Fatal("user toggled harness")
	}
	grant("devices", f.d.ID, "editor")
	if _, err := member.SetDeviceHarness(ctx, "", f.d.ID, "claude", false); err != nil {
		t.Fatal(err)
	}
	if code := f.e.code(token, "POST", "/api/devices/"+f.d.ID+"/reset", nil); code != 404 {
		t.Fatal("editor reset device", code)
	}
	upload := sdk.AssetUpload{Kind: "file", Filename: "file.txt", Name: "report", Access: []sdk.AccessGrant{memberGrant(bob.ID, "viewer")}}
	asset, err := owner.PublishAsset(ctx, "", "", 0, upload, strings.NewReader("original"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := member.GetAsset(ctx, "", asset.ID); err != nil || got.AccessRole != "viewer" {
		t.Fatal(got, err)
	}
	if _, err = member.GetAssetVersion(ctx, "", asset.ID, 1); !sdk.IsStatus(err, 404) {
		t.Fatal("viewer read content", err)
	}
	grant("assets", asset.ID, "user")
	if _, err = member.GetAssetVersion(ctx, "", asset.ID, 1); err != nil {
		t.Fatal(err)
	}
	upload.Access = nil
	if _, err = member.PublishAsset(ctx, "", asset.ID, 1, upload, strings.NewReader("data")); err == nil {
		t.Fatal("user published")
	}
	grant("assets", asset.ID, "editor")
	if _, err = member.PublishAsset(ctx, "", asset.ID, 1, upload, strings.NewReader("data")); err != nil {
		t.Fatal(err)
	}
	if err = member.DeleteAsset(ctx, "", asset.ID); err == nil {
		t.Fatal("editor deleted")
	}
	if err = owner.DeleteAsset(ctx, "", asset.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err = f.e.st.DB.Model(&models.ResourcePermission{}).Where("resource_type=? AND resource_id=?", "assets", asset.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("orphaned grant", count, err)
	}
}

func TestResourceAccessManifest(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	bob, token := f.e.user("bob", sdk.RoleUser)
	path := f.e.ts.URL + "/apis/agentuse.net/v1/namespaces/default/agents/" + kube.Name(f.agent)
	request := func(method, auth, body string, want int) kube.Object {
		t.Helper()
		req, err := http.NewRequest(method, path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+auth)
		req.Header.Set("Content-Type", "application/merge-patch+json")
		res, err := f.e.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("status %d want %d: %s", res.StatusCode, want, raw)
		}
		var obj kube.Object
		if want == 200 {
			if err = json.Unmarshal(raw, &obj); err != nil {
				t.Fatal(err)
			}
		}
		return obj
	}
	before := request("GET", f.token, "", 200)
	patch := `{"metadata":{"annotations":{"owner-only":"secret"}},"spec":{"access":[{"subject":{"kind":"User","name":"` + bob.ID + `"},"role":"editor"}]}}`
	after := request("PATCH", f.token, patch, 200)
	if before.Meta.Version == after.Meta.Version || after.Status["version"] != before.Status["version"] || after.Spec["access"] == nil || after.Spec["visibility"] != nil {
		t.Fatal("unexpected access-only update", after)
	}
	edit := request("GET", token, "", 200)
	if edit.Spec["access"] != nil || edit.Spec["manager"] == nil || edit.Meta.Annotations != nil {
		t.Fatal("editor projection", edit)
	}
	request("PATCH", token, `{"spec":{"access":[]}}`, 403)
	request("PATCH", token, `{"metadata":{"annotations":{"private":"mine"}}}`, 403)
	request("PATCH", token, `{"metadata":{"annotations":{"kubectl.kubernetes.io/last-applied-configuration":"editor copy"}},"spec":{"displayName":"renamed"}}`, 200)
	current := request("GET", f.token, "", 200)
	if len(current.Meta.Annotations) != 1 || current.Meta.Annotations["owner-only"] != "secret" {
		t.Error("editor update removed private metadata")
	}
	// Reject the complete write if any subject is invalid.
	request("PATCH", f.token, `{"spec":{"displayName":"invalid","access":[{"subject":{"kind":"User","name":"outside"},"role":"editor"}]}}`, 400)
	check := request("GET", f.token, "", 200)
	if check.Spec["displayName"] != "renamed" || check.Status["version"] != current.Status["version"] || !reflect.DeepEqual(check.Spec["access"], current.Spec["access"]) {
		t.Fatal("non-atomic grant and configuration update")
	}
	request("PATCH", f.token, `{"spec":{"access":[]}}`, 200)
	request("GET", token, "", 404)
	path = f.e.ts.URL + "/apis/agentuse.net/v1/namespaces/default/devices/" + kube.DeviceName(f.d.ID)
	request("PATCH", f.token, patch, 200)
	device := request("PATCH", token, `{"spec":{"displayName":"workstation"}}`, 200)
	if device.Spec["displayName"] != "workstation" || device.Spec["access"] != nil {
		t.Fatal("editor device update", device)
	}
	owner := sdk.New(f.e.ts.URL, f.token)
	item, err := owner.PublishAsset(t.Context(), "", "", 0, sdk.AssetUpload{Filename: "guide.txt", Kind: "file", Access: []sdk.AccessGrant{}}, strings.NewReader("guide"))
	if err != nil {
		t.Fatal(err)
	}
	path = f.e.ts.URL + "/apis/agentuse.net/v1/namespaces/default/assets/" + kube.Name(item.ID)
	request("GET", token, "", 404)
	request("PATCH", f.token, patch, 200)
	asset := request("GET", token, "", 200)
	if asset.Spec["access"] != nil || asset.Status["current_version"] != float64(1) {
		t.Fatal("editor asset projection", asset)
	}
	request("PATCH", token, `{"spec":{"access":[]}}`, 403)
	request("PATCH", f.token, `{"spec":{"access":[]}}`, 200)
	request("GET", token, "", 404)
}
