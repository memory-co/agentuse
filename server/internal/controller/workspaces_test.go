package controller

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func TestWorkspaceIsolation(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	admin, token := e.user("workspace-owner", agentuse.RoleAdmin)
	alice, aliceToken := e.user("workspace-member", agentuse.RoleUser)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sdk := agentuse.New(e.ts.URL, token)
	team, err := sdk.CreateWorkspace(ctx, agentuse.CreateWorkspaceRequest{Name: "Team"})
	if err != nil || team.ID == "" || team.ID == "default" {
		t.Fatal(team, err)
	}
	items, err := sdk.ListWorkspaces(ctx)
	if err != nil || len(items) != 2 || items[0].ID != "default" || items[1].ID != team.ID {
		t.Fatal(items, err)
	}
	root := "/api/workspaces/" + team.ID
	scoped := sdk.WithWorkspace(team.ID)
	base, err := sdk.CreateConversation(ctx, "", agentuse.CreateConversationRequest{Title: "Default conversation"})
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(e.ts.URL, "http")
	session := e.browserSession(admin)
	openBrowser := func(path string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, wsURL+path, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {session.String()}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		var ready browserNotice
		if err := wsjson.Read(ctx, conn, &ready); err != nil || ready.Type != "ready" {
			t.Fatal(ready, err)
		}
		return conn
	}
	defaultBrowser := openBrowser("/api/browser/ws")
	teamBrowser := openBrowser(root + "/browser/ws")
	conv, err := scoped.CreateConversation(ctx, "", agentuse.CreateConversationRequest{Title: "Team conversation"})
	if err != nil || conv.Conversation.WorkspaceID != team.ID {
		t.Fatal(conv, err)
	}
	var changed browserNotice
	if err := wsjson.Read(ctx, teamBrowser, &changed); err != nil || len(changed.Changes) == 0 || changed.Changes[0].WorkspaceID != team.ID || changed.Changes[0].ID != conv.Conversation.ID {
		t.Fatal(changed, err)
	}
	quiet, stop := context.WithTimeout(ctx, 350*time.Millisecond)
	defer stop()
	if err := wsjson.Read(quiet, defaultBrowser, &changed); err == nil {
		t.Fatal("non-default notification reached a default connection")
	}

	var issue agentuse.IssueDetail
	if err = scoped.Request(ctx, "", "POST", "/api/issues", agentuse.CreateIssueRequest{Title: "Scoped issue"}, &issue); err != nil {
		t.Fatal(err)
	}
	issuePath := "/api/issues/" + strconv.FormatInt(issue.Issue.ID, 10)
	if err = scoped.Request(ctx, "", "GET", issuePath, nil, &issue); err != nil || issue.Issue.WorkspaceID != team.ID {
		t.Fatal(issue, err)
	}
	if err = sdk.Request(ctx, "", "GET", issuePath, nil, nil); !agentuse.IsStatus(err, 404) {
		t.Fatal(err)
	}

	if _, err = scoped.GetConversation(ctx, "", base.Conversation.ID); !agentuse.IsStatus(err, 404) {
		t.Fatal(err)
	}
	if _, err = sdk.GetConversation(ctx, "", conv.Conversation.ID); !agentuse.IsStatus(err, 404) {
		t.Fatal(err)
	}
	if status := e.code(aliceToken, "GET", root+"/conversations", nil); status != 404 {
		t.Fatal(status)
	}
	if status := e.code(token, "PUT", root+"/conversations/"+conv.Conversation.ID+"/members/"+alice.ID, nil); status != 404 {
		t.Fatal("account outside the workspace was added to the conversation", status)
	}
	if status := e.req(token, "GET", root+"/conversations", nil, nil, actAsHeader, alice.ID).StatusCode; status != 404 {
		t.Fatal(status)
	}

	file, err := scoped.UploadAttachment(ctx, "", conv.Conversation.ID, "scope.txt", strings.NewReader("team contents"))
	if err != nil || !strings.HasPrefix(file.DownloadPath, root) || file.WorkspaceID != team.ID {
		t.Fatal(file, err)
	}
	if status := e.code(token, "GET", "/api"+strings.TrimPrefix(file.DownloadPath, root), nil); status != 404 {
		t.Fatal(status)
	}
	if status := e.code(token, "GET", file.DownloadPath, nil); status != 200 {
		t.Fatal(status)
	}
	stored, _, err := e.st.Files.OpenUse(ctx, e.st.DB, team.ID, file.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	defer stored.Close()
	if body, err := io.ReadAll(stored); err != nil || !bytes.Equal(body, []byte("team contents")) {
		t.Fatal(string(body), err)
	}
	if _, err = sdk.SendMessage(ctx, "", base.Conversation.ID, agentuse.MessageRequest{Prompt: "cross attachment", AttachmentIDs: []string{file.ID}}); !agentuse.IsStatus(err, 400) && !agentuse.IsStatus(err, 404) {
		t.Fatal(err)
	}

	members := root + "/members/"
	if status := e.code(token, "DELETE", members+admin.ID, nil); status != 400 {
		t.Fatal(status)
	}
	if status := e.code(token, "PUT", members+alice.ID, map[string]string{"role": "admin"}); status != 204 {
		t.Fatal(status)
	}
	for _, caller := range []string{token, aliceToken} {
		if status := e.code(caller, http.MethodPatch, root, map[string]string{"name": "Renamed"}); status != http.StatusNotFound {
			t.Fatal("workspace rename endpoint must be absent", status)
		}
	}
	items, err = sdk.ListWorkspaces(ctx)
	if err != nil || len(items) != 2 || items[1].ID != team.ID || items[1].Name != team.Name {
		t.Fatalf("workspace identity changed: %+v, %v", items, err)
	}
	if status := e.code(aliceToken, "POST", "/api/workspaces", map[string]string{"name": "Not allowed"}); status != 403 {
		t.Fatal(status)
	}
	if status := e.code(token, "DELETE", members+alice.ID, nil); status != 204 {
		t.Fatal(status)
	}
	if status := e.code(aliceToken, "GET", root+"/conversations", nil); status != 404 {
		t.Fatal(status)
	}

	device, err := scoped.CreateDevice(ctx, "", "team worker")
	if err != nil || device.WorkspaceID != team.ID || !strings.Contains(device.SetupCommand, "WORKSPACE_ID=") {
		t.Fatal("scoped provisioning failed", err)
	}
	credentials, err := securews.ImportDeviceKey(device.SetupToken)
	if err != nil {
		t.Fatal(err)
	}
	channel, policy, err := securews.ConnectForEnrollment(ctx, e.ts.URL, device.SetupServerPin, credentials)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := credentials.EnrollmentProof(policy, "team-worker")
	if err != nil {
		t.Fatal(err)
	}
	proof.WorkspaceEndpoints = false
	var result securews.AuthResult
	if err = channel.Write(ctx, proof); err != nil {
		t.Fatal(err)
	}
	if err = channel.Read(ctx, &result); err != nil || result.Type != "rejected" {
		t.Fatal("legacy client accepted for another workspace", err)
	}
	channel.Close()
	channel, policy, err = securews.ConnectForEnrollment(ctx, e.ts.URL, device.SetupServerPin, credentials)
	if err != nil {
		t.Fatal(err)
	}
	proof, err = credentials.EnrollmentProof(policy, "team-worker")
	if err != nil {
		t.Fatal(err)
	}
	if err = channel.Write(ctx, proof); err != nil {
		t.Fatal(err)
	}
	if err = channel.Read(ctx, &result); err != nil || result.Type != "enrolled" || result.WorkspaceID != team.ID {
		t.Fatal("scoped enrollment failed", err)
	}
	channel.Close()
	if _, err = credentials.SetCertificate(result.Certificate, time.Now()); err != nil {
		t.Fatal(err)
	}

	channel, result, err = securews.Authenticate(ctx, e.ts.URL, credentials)
	if err != nil || result.WorkspaceID != team.ID {
		t.Fatal("scoped authentication failed", err)
	}
	defer channel.Close()
	if err = channel.Write(ctx, protocol.Message{Type: protocol.TypeHeartbeat, ID: "first", FreeSessions: 1, Harnesses: []protocol.Harness{{Name: "claude"}}}); err != nil {
		t.Fatal(err)
	}
	var ack protocol.Message
	if err = channel.Read(ctx, &ack); err != nil || ack.Status != protocol.AckOK {
		t.Fatal(ack, err)
	}
	agent, err := scoped.CreateAgent(ctx, "", agentuse.CreateAgentRequest{AgentConfig: agentuse.AgentConfig{Name: "workspace runner", Manager: agentuse.AgentRuntime{Harness: "claude", DeviceID: device.ID}, Executors: []agentuse.AgentRuntime{{Harness: "claude", DeviceID: device.ID}}}})
	if err != nil || agent.WorkspaceID != team.ID {
		t.Fatal(agent, err)
	}
	if _, err = sdk.CreateAgent(ctx, "", agentuse.CreateAgentRequest{AgentConfig: agentuse.AgentConfig{Name: "wrong workspace", Manager: agentuse.AgentRuntime{Harness: "claude", DeviceID: device.ID}, Executors: []agentuse.AgentRuntime{{Harness: "claude", DeviceID: device.ID}}}}); err == nil {
		t.Fatal("cross-workspace device accepted")
	}
	if _, err = scoped.SendMessage(ctx, "", conv.Conversation.ID, agentuse.MessageRequest{Prompt: "test", ToAgentIDs: []string{agent.ID}}); err != nil {
		t.Fatal(err)
	}
	var delivery protocol.Message
	if err = channel.Read(ctx, &delivery); err != nil || delivery.Delivery == nil || delivery.Delivery.Access == nil {
		t.Fatal(delivery.Type, err)
	}
	accessClient := agentuse.New(e.ts.URL, delivery.Delivery.Access.Token)
	if _, err := accessClient.WithWorkspace(team.ID).GetConversation(ctx, "", conv.Conversation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := accessClient.GetConversation(ctx, "", conv.Conversation.ID); !agentuse.IsStatus(err, 403) {
		t.Fatal(err)
	}
}

func TestWorkspaceItemDefinitionAndRoutes(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	_, token := e.user("item-admin", agentuse.RoleAdmin)
	member, memberToken := e.user("item-member", agentuse.RoleUser)
	ctx := context.Background()
	client := agentuse.New(e.ts.URL, token)
	team, err := client.CreateWorkspace(ctx, agentuse.CreateWorkspaceRequest{Name: "Product"})
	if err != nil || team.ItemCode != "issue" || team.ItemName != "问题" || team.ItemIcon != "list-checks" {
		t.Fatal(team, err)
	}
	root := "/api/workspaces/" + team.ID
	if status := e.code(token, "PUT", root+"/members/"+member.ID, agentuse.WorkspaceMemberRequest{Role: "user"}); status != 204 {
		t.Fatal(status)
	}
	req := agentuse.UpdateItemDefinitionRequest{ItemCode: "requirement", ItemName: "需求", ItemIcon: "align-horizontal-distribute-center"}
	if status := e.code(memberToken, "PUT", root+"/item-definition", req); status != 403 {
		t.Fatal(status)
	}
	for _, bad := range []string{"assets", "members", "settings", "issues", "item-definition", "bad/path", "BadCode", "bad-"} {
		if status := e.code(token, "PUT", root+"/item-definition", agentuse.UpdateItemDefinitionRequest{ItemCode: bad, ItemName: req.ItemName}); status != 400 {
			t.Fatal(bad, status)
		}
	}
	badIcon := req
	badIcon.ItemIcon = "unknown-icon"
	if status := e.code(token, "PUT", root+"/item-definition", badIcon); status != 400 {
		t.Fatal(status)
	}
	saved, err := client.UpdateItemDefinition(ctx, team.ID, req)
	if err != nil || saved.ItemName != req.ItemName || saved.ItemCode != req.ItemCode || saved.ItemIcon != req.ItemIcon || saved.Name != team.Name {
		t.Fatal(saved, err)
	}
	updated, err := client.UpdateItemDefinition(ctx, team.ID, agentuse.UpdateItemDefinitionRequest{ItemCode: req.ItemCode, ItemName: req.ItemName})
	if err != nil || updated.ItemIcon != req.ItemIcon {
		t.Fatal(updated, err)
	}
	list, err := agentuse.New(e.ts.URL, memberToken).ListWorkspaces(ctx)
	if err != nil || len(list) != 2 || list[0].ItemCode != "issue" || list[0].ItemIcon != "list-checks" ||
		list[1].ItemCode != req.ItemCode || list[1].ItemIcon != req.ItemIcon {
		t.Fatal(err, list)
	}
	var created agentuse.IssueDetail
	if status := e.req(token, "POST", root+"/requirement", agentuse.CreateIssueRequest{Title: "Product design"}, &created).StatusCode; status != 201 {
		t.Fatal(status)
	}
	id := strconv.FormatInt(created.Issue.ID, 10)
	for _, prefix := range []string{root + "/requirement", root + "/issues"} {
		if status := e.code(token, "GET", prefix+"/"+id, nil); status != 200 {
			t.Fatal(prefix, status)
		}
	}
	for _, path := range []string{root + "/issue/" + id, "/api/workspaces/default/requirement/" + id, root + "/requirement/" + id + "/unknown"} {
		if status := e.code(token, "GET", path, nil); status != 404 {
			t.Fatal(path, status)
		}
	}
	if status := e.code(token, "OPTIONS", root+"/requirement/"+id, nil); status != 405 {
		t.Fatal(status)
	}
	if status := e.code(token, "GET", "/api/workspaces/default/issue", nil); status != 200 {
		t.Fatal(status)
	}
}

func TestWorkspaceNavigationAliases(t *testing.T) {
	e := newEnv(t, Config{})
	_, admin := e.user("menu-admin", agentuse.RoleAdmin)
	_, member := e.user("menu-member", agentuse.RoleUser)
	const endpoint = "/api/v1/namespaces/default/item-definition"
	entries := []agentuse.NavigationAlias{
		{ID: "explore", Code: "chat", Name: "对话"},
		{ID: "agents", Code: "team", Name: "助手", Icon: "rocket"},
		{ID: "node", Code: "hosts"},
		{ID: "models", Name: "模型仓库"},
		{ID: "assets", Icon: "folder"},
		{ID: "pages", Code: "reports"},
	}
	req := agentuse.UpdateItemDefinitionRequest{ItemCode: "ticket", ItemName: "工单", Navigation: &entries}
	if status := e.code(member, "PUT", endpoint, req); status != 403 {
		t.Fatal(status)
	}
	if status := e.code(admin, "PUT", endpoint, req); status != 200 {
		t.Fatal(status)
	}
	for _, bad := range [][]agentuse.NavigationAlias{
		{{ID: "settings"}}, {{ID: "models", Code: "node"}}, {{ID: "issues"}}, {{ID: "assets", Code: "settings"}}, {{ID: "assets", Code: "agents"}},
		{{ID: "assets", Code: "issue"}}, {{ID: "assets", Code: "ticket"}}, {{ID: "assets", Code: "a/b"}},
		{{ID: "agents", Icon: "not-an-icon"}}, {{ID: "agents", Name: "bad\nname"}},
		{{ID: "models"}, {ID: "models"}}, {{ID: "pages", Code: "a"}, {ID: "assets", Code: "a"}},
	} {
		invalid := req
		invalid.Navigation = &bad
		if status := e.code(admin, "PUT", endpoint, invalid); status != 400 {
			t.Fatal(bad, status)
		}
	}
	req.Navigation = nil
	req.ItemCode = "team"
	if status := e.code(admin, "PUT", endpoint, req); status != 400 {
		t.Fatal(status)
	}
	req.ItemCode = "task"
	if status := e.code(admin, "PUT", endpoint, req); status != 200 {
		t.Fatal(status)
	}
	list, err := agentuse.New(e.ts.URL, member).ListWorkspaces(context.Background())
	if err != nil || len(list) != 1 || list[0].ItemCode != "task" || !slices.Equal(list[0].Navigation, entries) {
		t.Fatal(list, err)
	}
	matches := func(path string) bool {
		r, err := http.NewRequest("GET", e.ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return e.srv.isWorkspaceWebRoute(r)
	}
	for _, path := range []string{"/default/agents", "/default/team/help/use", "/default/task", "/default/chat/conversations/123", "/default/reports/detail", "/default/hosts"} {
		if !matches(path) {
			t.Fatal(path)
		}
	}
	if matches("/another/team") || matches("/default/ticket") || matches("/default/missing") {
		t.Fatal("unexpected route")
	}
	if status := e.code(admin, "GET", "/api/workspaces/default/team", nil); status != 404 {
		t.Fatal("web alias leaked into API", status)
	}
	req.Navigation = &[]agentuse.NavigationAlias{}
	if status := e.code(admin, "PUT", endpoint, req); status != 200 || matches("/default/team") || !matches("/default/task") {
		t.Fatal("reset", status)
	}
}
