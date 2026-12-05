package controller

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestSavedViewsShareStorageAndKeepTheirScopes(t *testing.T) {
	e := newEnv(t, Config{})
	migrator := e.st.DB.Migrator()
	if !migrator.HasTable(&models.View{}) || migrator.HasTable("issue_views") || migrator.HasTable("navigation_views") {
		t.Fatal("expected only the unified views table")
	}
	_, adminToken := e.user("nav-admin", sdk.RoleAdmin)
	member, memberToken := e.user("nav-member", sdk.RoleUser)
	mobile := "/api/workspaces/default/views/navigation/mobile"
	desktop := "/api/workspaces/default/views/navigation/desktop"
	defaultMobile := []string{"explore", "agents"}
	defaultDesktop := []string{"explore", "issues", "agents", "devices", "models", "assets"}
	assertView := func(token, method, path string, body any, want []string) {
		t.Helper()
		var got sdk.NavigationView
		status := e.req(token, method, path, body, &got).StatusCode
		if status != http.StatusOK || !reflect.DeepEqual(got.Items, want) {
			t.Fatalf("%s %s = %d %v, want 200 %v", method, path, status, got.Items, want)
		}
	}

	assertView(adminToken, "GET", mobile, nil, defaultMobile)
	assertView(adminToken, "GET", desktop, nil, defaultDesktop)
	pinned := []string{"agents", "explore", "assets"}
	reordered := []string{"agents", "explore", "issues", "devices", "models", "assets"}
	assertView(adminToken, "PUT", mobile, sdk.NavigationView{Items: pinned}, pinned)
	assertView(adminToken, "GET", desktop, nil, defaultDesktop)
	assertView(adminToken, "PUT", desktop, sdk.NavigationView{Items: reordered}, reordered)
	assertView(adminToken, "GET", mobile, nil, pinned)
	assertView(memberToken, "GET", mobile, nil, defaultMobile)

	issuePath := "/api/workspaces/default/issues/views"
	var personal, shared sdk.IssueView
	for _, saved := range []struct {
		name   string
		public bool
		view   *sdk.IssueView
	}{{"Mobile", false, &personal}, {"Desktop", true, &shared}} {
		input := sdk.SaveIssueView{Name: saved.name, Public: saved.public, Scope: "mine", Status: "open", Layout: "board", Execution: "waiting"}
		if got := e.req(adminToken, "POST", issuePath, input, saved.view).StatusCode; got != http.StatusCreated ||
			saved.view.ID == "" || saved.view.Name != input.Name || saved.view.Public != input.Public ||
			saved.view.Scope != input.Scope || saved.view.Status != input.Status || saved.view.Layout != input.Layout || saved.view.Execution != input.Execution {
			t.Fatalf("save issue view = %d %+v", got, saved.view)
		}
	}
	assertIssues := func(token, path string, want []sdk.IssueView) {
		t.Helper()
		var got []sdk.IssueView
		if status := e.req(token, "GET", path, nil, &got).StatusCode; status != http.StatusOK || !reflect.DeepEqual(got, want) {
			t.Fatalf("GET %s = %d %+v, want 200 %+v", path, status, got, want)
		}
	}
	assertIssues(adminToken, issuePath, []sdk.IssueView{shared, personal})
	assertIssues(memberToken, issuePath, []sdk.IssueView{shared})
	assertView(adminToken, "GET", desktop, nil, reordered)

	ctx := context.Background()
	admin := sdk.New(e.ts.URL, adminToken)
	team, err := admin.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Navigation team"})
	if err != nil {
		t.Fatal(err)
	}
	var teamMobile sdk.NavigationView
	if err := admin.WithWorkspace(team.ID).Request(ctx, "", "GET", "/api/views/navigation/mobile", nil, &teamMobile); err != nil ||
		!reflect.DeepEqual(teamMobile.Items, defaultMobile) {
		t.Fatalf("another workspace's mobile view = %v, err = %v", teamMobile.Items, err)
	}
	assertIssues(adminToken, "/api/workspaces/"+team.ID+"/issues/views", []sdk.IssueView{})

	for _, invalid := range []struct{ path, body string }{
		{mobile, `{}`},
		{mobile, `{"items":["explore","explore"]}`},
		{mobile, `{"items":["settings"]}`},
		{desktop, `{"items":["explore"]}`},
		{"/api/views/navigation/tablet", `{"items":["explore"]}`},
	} {
		if got := e.code(adminToken, "PUT", invalid.path, invalid.body); got != http.StatusBadRequest {
			t.Errorf("PUT %s %s = %d, want 400", invalid.path, invalid.body, got)
		}
	}
	if got := e.req(adminToken, "PUT", mobile, sdk.NavigationView{Items: defaultMobile}, nil, actAsHeader, member.ID).StatusCode; got != http.StatusForbidden {
		t.Errorf("PUT as another member = %d, want 403", got)
	}
	if got := e.code("", "GET", mobile, nil); got != http.StatusUnauthorized {
		t.Errorf("GET as anonymous = %d, want 401", got)
	}
	assertView(adminToken, "GET", mobile, nil, pinned)
	assertView(adminToken, "PUT", mobile, sdk.NavigationView{Items: []string{}}, []string{})
	assertView(adminToken, "GET", mobile, nil, []string{})
	assertView(adminToken, "GET", desktop, nil, reordered)
	assertIssues(adminToken, issuePath, []sdk.IssueView{shared, personal})
}
