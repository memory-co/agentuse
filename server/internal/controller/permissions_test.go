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
	}{{"private", 0}, {"shared", 1}, {"namespace", 0}} {
		rows, err := f.e.st.AgentService.ListAgents(ctx, bob, sdk.AgentFilterGroups{{{Field: "access", Value: tc.value}}})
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
	check(f.token, "POST", "/api/agents", map[string]any{"visibility": "workspace"}, 400)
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
	if status := f.e.code(f.token, "PATCH", "/api/devices/"+f.d.ID+"/visibility", map[string]string{"visibility": "workspace"}); status != 404 && status != 405 {
		t.Fatalf("unexpected status on removed visibility route: %d", status)
	}
	grant("devices", f.d.ID, "viewer")
	if ds, err := member.ListDevices(ctx, ""); err != nil || len(ds) != 1 || ds[0].AccessRole != "viewer" || ds[0].SetupCommand != "" {
		t.Fatal(ds, err)
	}
	if _, err := member.CreateAgent(ctx, "", agent); err == nil {
		t.Fatal("viewer used device")
	}
	for _, role := range []string{"user", "editor"} {
		grant("devices", f.d.ID, role)
		if _, err := member.CreateAgent(ctx, "", agent); err == nil {
			t.Fatal("device grant exposed private harness", role)
		}
		if _, err := member.SetDeviceHarnessScope(ctx, "", f.d.ID, "claude", sdk.HarnessNamespace); err == nil {
			t.Fatal("non-owner shared harness", role)
		}
	}
	if _, err := owner.SetDeviceHarnessScope(ctx, "", f.d.ID, "claude", sdk.HarnessNamespace); err != nil {
		t.Fatal(err)
	}
	if _, err := member.CreateAgent(ctx, "", agent); err != nil {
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
	request("PATCH", token, `{"spec":{"harnesses":{"claude":"namespace"}}}`, 403)
	request("PATCH", f.token, `{"spec":{"harnesses":{"claude":true}}}`, 400)
	request("PATCH", f.token, `{"spec":{"displayName":"bad","harnesses":{"claude":"all"}}}`, 400)
	shared := request("PATCH", f.token, `{"spec":{"harnesses":{"claude":"namespace"}}}`, 200)
	if shared.Spec["displayName"] != "workstation" || shared.Spec["harnesses"].(map[string]any)["claude"] != "namespace" {
		t.Fatal("harness scope projection or atomic update failed", shared.Spec)
	}
	owner := sdk.New(f.e.ts.URL, f.token)
	if d, err := owner.SetDeviceHarnessScope(t.Context(), "", f.d.ID, "claude", sdk.HarnessPrivate); err != nil || d.Harnesses[0].Scope != sdk.HarnessPrivate {
		t.Fatal("could not revoke kubectl grant from SDK", err)
	}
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

func namespaceUse() []sdk.AccessGrant {
	return []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: "NamespaceMembers"}, Role: "user"}}
}

func TestResourceAccessPage(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	ctx := t.Context()
	_, ownerToken := e.user("author", sdk.RoleUser)
	bob, token := e.user("bob", sdk.RoleUser)
	owner, member := sdk.New(e.ts.URL, ownerToken), sdk.New(e.ts.URL, token)
	const src = `import {Page} from "@agentuse/ui"; export default <Page title="Published"/>`
	in := sdk.PageInput{Name: "report", Title: "Report", Source: src, Access: []sdk.AccessGrant{memberGrant(bob.ID, "viewer")}}
	var p sdk.Page
	if err := owner.Request(ctx, "", "POST", "/api/pages", in, &p); err != nil {
		t.Fatal(err)
	}
	if !p.Shared || p.AccessRole != "owner" {
		t.Fatal(p)
	}
	path := "/api/pages/report"
	check := func(method, suffix string, body any, want int) {
		t.Helper()
		if got := e.code(token, method, path+suffix, body); got != want {
			t.Fatalf("%s %s got %d want %d", method, suffix, got, want)
		}
	}
	check("GET", "/render", nil, 404)
	if e.code(ownerToken, "POST", path+"/publish", sdk.PageRevision{Version: 1, BaseVersion: 1}) != 200 {
		t.Fatal("publish")
	}
	check("GET", "/render", nil, 200)
	check("GET", "/source", nil, 403)
	check("GET", "/access", nil, 404)
	grant := func(grants []sdk.AccessGrant) {
		t.Helper()
		if err := owner.SetResourceAccess(ctx, "", "pages", p.Name, grants); err != nil {
			t.Fatal(err)
		}
	}
	grant(namespaceUse())
	in.BaseVersion, in.Access = 1, nil
	if err := owner.Request(ctx, "", "PUT", path+"/source", in, &p); err != nil {
		t.Fatal(err)
	}
	var rows []sdk.Page
	if err := member.Request(ctx, "", "GET", "/api/pages", nil, &rows); err != nil || len(rows) != 1 || rows[0].Version != 1 || rows[0].AccessRole != "user" {
		t.Fatal(rows, err)
	}
	check("GET", "/source", nil, 200)
	check("GET", "/source?version=2", nil, 404)
	check("PUT", "/source", in, 403)
	grant([]sdk.AccessGrant{memberGrant(bob.ID, "editor")})
	check("GET", "/source?version=2", nil, 200)
	in.BaseVersion = 2
	in.Access = namespaceUse()
	check("PUT", "/source", in, 403)
	in.Access = nil
	check("PUT", "/source", in, 200)
	check("POST", "/publish", sdk.PageRevision{Version: 3, BaseVersion: 3}, 200)
	check("DELETE", "", nil, 403)
	grant([]sdk.AccessGrant{})
	check("GET", "/render", nil, 404)
	grant(namespaceUse())
	if got := e.code(ownerToken, "DELETE", path, nil); got != 204 {
		t.Fatal(got)
	}
	if grants, err := e.st.PermissionService.Grants(ctx, e.st.DB, "pages", p.Name); err != nil || len(grants) != 0 {
		t.Fatal(grants, err)
	}
}

func TestResourceAccessPort(t *testing.T) {
	e := newEnv(t, Config{})
	ctx := t.Context()
	owner, ot := e.user("owner", sdk.RoleUser)
	bob, bt := e.user("bob", sdk.RoleUser)
	_, at := e.user("admin", sdk.RoleAdmin)
	api, member := sdk.New(e.ts.URL, ot), sdk.New(e.ts.URL, bt)
	d := e.deviceWith(owner, "claude")
	svc := e.st.IngressService
	p, err := svc.ChangePort(ctx, owner, d.ID, "", &sdk.DevicePortRequest{Port: 3500})
	if err != nil {
		t.Fatal(err)
	}
	path := kube.Prefix + "/namespaces/default/deviceports/" + p.ID
	changes := 0
	e.st.PermissionService.PortsChanged = func(ns, id string) {
		if ns == "default" && id == d.ID {
			changes++
		}
	}
	grant := func(gs []sdk.AccessGrant) {
		t.Helper()
		if err := api.SetResourceAccess(ctx, "", "deviceports", p.ID, gs); err != nil {
			t.Fatal(err)
		}
	}
	broker := e.st.PermissionService.Changes
	adminEvents, stopAdmin := broker.Subscribe("admin", true)
	defer stopAdmin()
	memberEvents, stopMember := broker.Subscribe(bob.ID, false)
	defer stopMember()
	grant([]sdk.AccessGrant{memberGrant(bob.ID, "viewer")})
	if events := adminEvents.Drain(); len(events) != 0 {
		t.Fatal("unrelated administrator received private port events", events)
	}
	if events := memberEvents.Drain(); len(events) != 1 || events[0].ID != p.ID {
		t.Fatal("missing port grant notification", events)
	}
	if changes != 1 {
		t.Fatal("proxy was not refreshed")
	}
	if err := svc.RecordPortPreview(ctx, bob, p.ID); err == nil {
		t.Fatal("viewer used preview")
	}
	if ds, err := member.ListDevices(ctx, ""); err != nil || len(ds) != 0 {
		t.Fatal(ds, err)
	}
	var ports sdk.DevicePorts
	if err := member.Request(ctx, "", "GET", "/api/deviceports", nil, &ports); err != nil || len(ports.Ports) != 1 || ports.Ports[0].AccessRole != "viewer" {
		t.Fatal(ports, err)
	}
	for _, tok := range []string{at, bt} {
		if st := e.code(tok, "GET", path+"/access", nil); st != 404 {
			t.Fatal("ungranted ACL read", st)
		}
		if st := e.code(tok, "PUT", path+"/access", sdk.ResourceAccess{Access: namespaceUse()}); st != 404 {
			t.Fatal(st)
		}
	}
	if st := e.req(at, "PUT", path+"/access", sdk.ResourceAccess{Access: namespaceUse()}, nil, actAsHeader, owner.ID).StatusCode; st != 403 {
		t.Fatal("impersonated port ACL", st)
	}
	var obj kube.Object
	patch := `{"spec":{"access":[{"subject":{"kind":"NamespaceMembers"},"role":"user"}]}}`
	if st := e.req(ot, "PATCH", path, patch, &obj, "Content-Type", "application/merge-patch+json").StatusCode; st != 200 || obj.Spec["access"] == nil {
		t.Fatal(st, obj)
	}
	if err := svc.RecordPortPreview(ctx, bob, p.ID); err != nil {
		t.Fatal(err)
	}
	obj = kube.Object{}
	if st := e.req(bt, "GET", path, nil, &obj).StatusCode; st != 200 || obj.Spec["access"] != nil {
		t.Fatal(st, obj)
	}
	grant([]sdk.AccessGrant{memberGrant(bob.ID, "editor")})
	off := false
	if _, err := svc.ChangePort(ctx, bob, d.ID, p.ID, &sdk.DevicePortRequest{Port: 3500, Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []*sdk.DevicePortRequest{nil, {Port: 8080}, {Port: 3500, Access: namespaceUse()}} {
		if _, err := svc.ChangePort(ctx, bob, d.ID, p.ID, in); err == nil {
			t.Fatalf("editor exceeded grant %#v", in)
		}
	}
	if _, err := svc.ChangePort(ctx, owner, d.ID, p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if grants, err := e.st.PermissionService.Grants(ctx, e.st.DB, "deviceports", p.ID); err != nil || len(grants) != 0 {
		t.Fatal(grants, err)
	}
}
