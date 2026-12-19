package controller

import (
	"context"
	"encoding/json"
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
	admin, adminToken := e.user("nav-admin", sdk.RoleAdmin)
	member, memberToken := e.user("nav-member", sdk.RoleUser)
	const path = "/api/workspaces/default/views"
	mobile := path + "?kind=navigation&key=mobile"
	desktop := path + "?kind=navigation&key=desktop"
	issuePath := path + "?kind=issue"
	defaultMobile := []string{"explore", "agents"}
	defaultDesktop := []string{"explore", "issues", "agents", "node", "models", "assets", "pages"}

	assertNavigation := func(got sdk.View, surface string, want []string) {
		t.Helper()
		var config sdk.NavigationViewConfig
		if err := json.Unmarshal(got.Config, &config); err != nil || got.Kind != sdk.ViewKindNavigation ||
			got.Key != surface || got.Public || !reflect.DeepEqual(config.Items, want) {
			t.Fatalf("navigation view %s: %+v with items %v, want %v, error %v", surface, got, config.Items, want, err)
		}
	}
	listNavigation := func(token, endpoint, surface string, want []string) {
		t.Helper()
		var got []sdk.View
		status := e.req(token, "GET", endpoint, nil, &got).StatusCode
		if status != http.StatusOK || len(got) != 1 {
			t.Fatalf("GET %s = %d %+v", endpoint, status, got)
		}
		assertNavigation(got[0], surface, want)
	}
	saveNavigation := func(surface string, items []string) {
		t.Helper()
		config, err := json.Marshal(sdk.NavigationViewConfig{Items: items})
		if err != nil {
			t.Fatal(err)
		}
		var got sdk.View
		input := sdk.SaveView{Kind: sdk.ViewKindNavigation, Key: surface, Config: config}
		if status := e.req(adminToken, "POST", path, input, &got).StatusCode; status != http.StatusOK || got.Owner != admin.ID {
			t.Fatalf("POST navigation = %d %+v", status, got)
		}
		assertNavigation(got, surface, items)
	}

	listNavigation(adminToken, mobile, "mobile", defaultMobile)
	listNavigation(adminToken, desktop, "desktop", defaultDesktop)
	pinned := []string{"agents", "explore", "assets"}
	reordered := []string{"agents", "explore", "issues", "node", "models", "assets", "pages"}
	saveNavigation("mobile", pinned)
	listNavigation(adminToken, desktop, "desktop", defaultDesktop)
	saveNavigation("desktop", reordered)
	listNavigation(adminToken, mobile, "mobile", pinned)
	listNavigation(memberToken, mobile, "mobile", defaultMobile)
	var navigation []sdk.View
	if status := e.req(adminToken, "GET", path+"?kind=navigation", nil, &navigation).StatusCode; status != http.StatusOK || len(navigation) != 2 {
		t.Fatalf("list both navigation slots = %d %+v", status, navigation)
	}

	var initial []sdk.View
	if status := e.req(adminToken, "GET", issuePath, nil, &initial).StatusCode; status != http.StatusOK || len(initial) != 0 {
		t.Fatalf("new account must start with no item views: %d %+v", status, initial)
	}
	const issueConfig = `{"scope":"mine","status":"open","layout":"board"}`
	normalized := `{"layout":"board","filters":[[{"field":"created_by","value":"` + admin.ID + `"},{"field":"status","value":"open"}]]}`
	saveIssue := func(name string, shared bool) sdk.View {
		t.Helper()
		input := sdk.SaveView{Kind: sdk.ViewKindIssue, Name: name, Public: shared, Config: json.RawMessage(issueConfig)}
		var got sdk.View
		if status := e.req(adminToken, "POST", path, input, &got).StatusCode; status != http.StatusCreated ||
			got.Kind != sdk.ViewKindIssue || got.Key == "" || got.Owner != admin.ID ||
			got.Name != name || got.Public != shared || string(got.Config) != normalized {
			t.Fatalf("POST issue view = %d %+v", status, got)
		}
		return got
	}
	personal := saveIssue("Mobile", false)
	shared := saveIssue("Desktop", true)
	assertIssues := func(token, endpoint string, want []sdk.View) {
		t.Helper()
		var got []sdk.View
		if status := e.req(token, "GET", endpoint, nil, &got).StatusCode; status != http.StatusOK || !reflect.DeepEqual(got, want) {
			t.Fatalf("GET %s = %d %+v, want 200 %+v", endpoint, status, got, want)
		}
	}
	assertIssues(adminToken, issuePath, []sdk.View{shared, personal})
	assertIssues(memberToken, issuePath, []sdk.View{shared})
	assertIssues(memberToken, issuePath+"&key="+personal.Key, []sdk.View{})
	assertIssues(memberToken, issuePath+"&key="+shared.Key, []sdk.View{shared})

	ctx := context.Background()
	api := sdk.New(e.ts.URL, adminToken)
	team, err := api.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Navigation team"})
	if err != nil {
		t.Fatal(err)
	}
	var teamMobile []sdk.View
	if err := api.WithWorkspace(team.ID).Request(ctx, "", "GET", "/api/views?kind=navigation&key=mobile", nil, &teamMobile); err != nil || len(teamMobile) != 1 {
		t.Fatalf("another workspace's mobile view = %+v, err = %v", teamMobile, err)
	}
	assertNavigation(teamMobile[0], "mobile", defaultMobile)
	assertIssues(adminToken, "/api/workspaces/"+team.ID+"/views?kind=issue", []sdk.View{})

	for _, input := range []string{
		`{"kind":"navigation","key":"mobile","config":{}}`,
		`{"kind":"navigation","key":"mobile","config":{"items":["explore","explore"]}}`,
		`{"kind":"navigation","key":"mobile","config":{"items":["settings"]}}`,
		`{"kind":"navigation","key":"desktop","config":{"items":["explore"]}}`,
		`{"kind":"navigation","key":"tablet","config":{"items":["explore"]}}`,
		`{"kind":"navigation","key":"mobile","public":true,"config":{"items":[]}}`,
		`{"kind":"issue","name":"View","config":{"items":[]}}`,
		`{"kind":"issue","name":"View","config":{"status":"all","layout":"list","follower":"$me"}}`,
		`{"kind":"issue","name":"View","config":{"layout":"list","filters":[[]]}}`,
		`{"kind":"issue","name":"View","config":{"layout":"list","conversation_member":"` + admin.ID + `"}}`,
		`{"kind":"issue","name":"View","config":{"layout":"list","execution":"waiting"}}`,
		`{"kind":"issue","name":"View","config":{"layout":"list","filters":[[{"field":"execution","value":"waiting"}]]}}`,
		`{"kind":"issue","name":"View","config":{"layout":"list","filters":[[{"field":"conversation_member","value":"` + admin.ID + `"}]]}}`,
		`{"kind":"issue","name":"View","config":{"layout":"list","filters":[[{"field":"follower","value":"$me"}]]}}`,
		`{"kind":"issue","key":"mobile","name":"View","config":` + issueConfig + `}`,
		`{"kind":"unknown","config":{}}`,
	} {
		if got := e.code(adminToken, "POST", path, input); got != http.StatusBadRequest {
			t.Errorf("POST %s = %d, want 400", input, got)
		}
	}
	if status := e.code(adminToken, "GET", path+"?kind=unknown", nil); status != http.StatusBadRequest {
		t.Errorf("unknown view kind = %d, want 400", status)
	}
	if status := e.req(adminToken, "GET", mobile, nil, nil, actAsHeader, member.ID).StatusCode; status != http.StatusForbidden {
		t.Errorf("GET navigation as another member = %d, want 403", status)
	}
	if status := e.req(adminToken, "POST", path, `{"kind":"navigation","key":"mobile","config":{"items":[]}}`, nil, actAsHeader, member.ID).StatusCode; status != http.StatusForbidden {
		t.Errorf("POST navigation as another member = %d, want 403", status)
	}
	if status := e.code("", "GET", mobile, nil); status != http.StatusUnauthorized {
		t.Errorf("GET as anonymous = %d, want 401", status)
	}

	listNavigation(adminToken, mobile, "mobile", pinned)
	saveNavigation("mobile", []string{})
	listNavigation(adminToken, mobile, "mobile", []string{})
	listNavigation(adminToken, desktop, "desktop", reordered)
	assertIssues(adminToken, issuePath, []sdk.View{shared, personal})

	existingConfig := `{"layout":"list","filters":[` +
		`[{"field":"created_by","value":"` + admin.ID + `"},{"field":"status","value":"open"}],` +
		`[{"field":"follower","value":"` + member.ID + `"},{"field":"status","value":"open"}]]}`
	existing := models.View{
		Namespace: "default", Kind: sdk.ViewKindIssue, Owner: member.ID,
		ViewKey: "236d6b0f-7daf-4232-9c53-a91bf3cf620d", Name: "Existing view",
		Config: models.JSON(`{"status":"open","layout":"list","created_by":"` + admin.ID + `","follower":"` + member.ID + `","match_any_person":true}`),
	}
	if err := e.st.DB.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}
	assertIssues(memberToken, issuePath+"&key="+existing.ViewKey, []sdk.View{{
		Kind: existing.Kind, Key: existing.ViewKey, Owner: existing.Owner, Name: existing.Name, Config: json.RawMessage(existingConfig),
	}})

	for _, attempt := range []struct{ token, path string }{
		{memberToken, path + "/" + personal.Key},
		{memberToken, path + "/" + shared.Key},
		{adminToken, "/api/workspaces/" + team.ID + "/views/" + shared.Key},
		{adminToken, path + "/desktop"},
		{adminToken, path + "/participating"},
	} {
		if status := e.code(attempt.token, "DELETE", attempt.path, nil); status != http.StatusNotFound {
			t.Errorf("DELETE %s = %d, want 404", attempt.path, status)
		}
	}
	assertIssues(adminToken, issuePath, []sdk.View{shared, personal})
	for _, view := range []sdk.View{personal, shared} {
		if status := e.code(adminToken, "DELETE", path+"/"+view.Key, nil); status != http.StatusNoContent {
			t.Errorf("DELETE owned issue view = %d, want 204", status)
		}
	}
	assertIssues(adminToken, issuePath, []sdk.View{})
	assertIssues(memberToken, issuePath+"&key="+shared.Key, []sdk.View{})
	listNavigation(adminToken, desktop, "desktop", reordered)

	input := sdk.SaveView{Kind: sdk.ViewKindIssue, Name: "Grouped filters", Public: true,
		Config: json.RawMessage(`{"layout":"board","filters":[` +
			`[{"field":"created_by","value":"` + admin.ID + `"},{"field":"status","value":"open"}],` +
			`[{"field":"follower","value":"` + member.ID + `"},{"field":"status","value":"closed"}]]}`)}
	var created sdk.View
	if got := e.req(adminToken, "POST", path, input, &created).StatusCode; got != http.StatusCreated ||
		string(created.Config) != string(input.Config) {
		t.Fatalf("Save explicit filters: %d %+v", got, created)
	}
	assertIssues(adminToken, issuePath, []sdk.View{created})
	assertIssues(memberToken, issuePath+"&key="+created.Key, []sdk.View{created})

	const filters = `[[{"field":"status","value":"closed"}]]`
	replace := `{"filters":` + filters + `}`
	endpoint := path + "/" + created.Key
	for _, attempt := range []struct{ token, path string }{
		{memberToken, endpoint},
		{adminToken, "/api/workspaces/" + team.ID + "/views/" + created.Key},
		{adminToken, path + "/desktop"},
		{adminToken, path + "/participating"},
		{adminToken, path + "/" + shared.Key},
	} {
		if status := e.code(attempt.token, http.MethodPatch, attempt.path, replace); status != http.StatusNotFound {
			t.Errorf("PATCH %s = %d, want 404", attempt.path, status)
		}
	}
	for _, invalid := range []string{
		`{}`, `{"filters":null}`, `{"filters":[[]]}`, `{"filters":[],"layout":"list"}`,
		`{"filters":[[{"field":"execution","value":"waiting"}]]}`,
		`{"filters":[[{"field":"conversation_member","value":"` + admin.ID + `"}]]}`,
	} {
		if status := e.code(adminToken, http.MethodPatch, endpoint, invalid); status != http.StatusBadRequest {
			t.Errorf("PATCH %s = %d, want 400", invalid, status)
		}
	}
	assertIssues(adminToken, issuePath, []sdk.View{created})

	want := created
	want.Config = json.RawMessage(`{"layout":"board","filters":` + filters + `}`)
	for range 2 {
		var updated sdk.View
		if status := e.req(adminToken, http.MethodPatch, endpoint, replace, &updated).StatusCode; status != http.StatusOK || !reflect.DeepEqual(updated, want) {
			t.Fatalf("PATCH issue filters = %d %+v, want %+v", status, updated, want)
		}
	}
	assertIssues(adminToken, issuePath, []sdk.View{want})
	assertIssues(memberToken, issuePath+"&key="+created.Key, []sdk.View{want})

	var cleared sdk.View
	if status := e.req(memberToken, http.MethodPatch, path+"/"+existing.ViewKey, `{"filters":[]}`, &cleared).StatusCode; status != http.StatusOK ||
		string(cleared.Config) != `{"layout":"list"}` {
		t.Fatalf("clear filters on legacy view = %d %+v", status, cleared)
	}
	assertIssues(memberToken, issuePath+"&key="+existing.ViewKey, []sdk.View{cleared})
}

func TestAgentViews(t *testing.T) {
	e := newEnv(t, Config{})
	owner, token := e.user("owner", sdk.RoleAdmin)
	_, other := e.user("reader", sdk.RoleUser)
	const path = "/api/workspaces/default/views"
	assertViews := func(token, kind string, want ...sdk.View) {
		t.Helper()
		var got []sdk.View
		if code := e.req(token, "GET", path+"?kind="+kind, nil, &got).StatusCode; code != 200 || len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("list %s views = %d %+v, want %+v", kind, code, got, want)
		}
	}
	assertViews(token, "agent")
	const config = `{"filters":[[{"field":"harness","value":"codex"},{"field":"access","value":"namespace"}]]}`
	save := func(name string, public bool) sdk.View {
		t.Helper()
		input := sdk.SaveView{Kind: sdk.ViewKindAgent, Name: name, Public: public, Config: json.RawMessage(config)}
		var v sdk.View
		if code := e.req(token, "POST", path, input, &v).StatusCode; code != 201 || v.Kind != "agent" || v.Owner != owner.ID ||
			v.Key == "" || v.Name != name || v.Public != public || string(v.Config) != config {
			t.Fatalf("save = %d %+v", code, v)
		}
		return v
	}
	private, shared := save("Mine", false), save("Team", true)
	assertViews(token, "agent", private, shared)
	assertViews(other, "agent", shared)
	assertViews(token, "issue")
	endpoint := path + "/" + shared.Key
	if e.code(other, "PATCH", endpoint, `{"filters":[]}`) != 404 || e.code(other, "DELETE", endpoint, nil) != 404 {
		t.Fatal("member could edit another user's shared view")
	}
	for _, invalid := range []string{`{"layout":"board","filters":[]}`, `{"filters":[[]]}`,
		`{"filters":[[{"field":"created_by","value":"user"}]]}`, `{"filters":[[{"field":"access","value":"all"}]]}`} {
		if e.code(token, "POST", path, `{"kind":"agent","name":"invalid","config":`+invalid+`}`) != 400 ||
			e.code(token, "PATCH", endpoint, invalid) != 400 {
			t.Errorf("invalid agent view accepted: %s", invalid)
		}
	}
	assertViews(other, "agent", shared)
	for _, body := range []string{`{"filters":[[{"field":"user_id","value":"` + owner.ID + `"}],[{"field":"access","value":"namespace"}]]}`, `{"filters":[]}`} {
		var updated sdk.View
		shared.Config = json.RawMessage(body)
		if code := e.req(token, "PATCH", endpoint, body, &updated).StatusCode; code != 200 || !reflect.DeepEqual(updated, shared) {
			t.Fatalf("patch = %d %+v, want %+v", code, updated, shared)
		}
		assertViews(other, "agent", shared)
	}
	if code := e.code(token, "DELETE", endpoint, nil); code != 204 {
		t.Fatalf("delete shared agent view = %d", code)
	}
	assertViews(other, "agent")
	assertViews(token, "agent", private)
}

func TestNodeSavedViews(t *testing.T) {
	e := newEnv(t, Config{})
	_, token := e.user("node-views", sdk.RoleAdmin)
	for _, tc := range []struct {
		field, value string
		want         int
	}{
		{"type", "machine", http.StatusCreated}, {"type", "vm", http.StatusBadRequest}, {"other", "machine", http.StatusBadRequest},
	} {
		config, err := json.Marshal(sdk.NodeViewConfig{Filters: sdk.NodeFilterGroups{{{Field: tc.field, Value: tc.value}}}})
		if err != nil {
			t.Fatal(err)
		}
		var v sdk.View
		res := e.req(token, "POST", "/api/workspaces/default/views", sdk.SaveView{Kind: sdk.ViewKindNode, Name: "Hosts", Config: config}, &v)
		if res.StatusCode != tc.want || tc.want == http.StatusCreated && v.Key == "" {
			t.Fatalf("%+v: %d %+v", tc, res.StatusCode, v)
		}
	}
}
