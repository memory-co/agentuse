package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const routeEndpoint = "/api/v1/namespaces/default/routers"

func TestNamespaceRoutes(t *testing.T) {
	e := newEnv(t, Config{})
	_, admin := e.user("route-admin", sdk.RoleAdmin)
	_, user := e.user("route-user", sdk.RoleUser)
	change := func(want int, definitions ...sdk.RouteDefinition) {
		t.Helper()
		if got := e.code(admin, "PUT", routeEndpoint, sdk.UpdateRoutes{Routes: definitions}); got != want {
			t.Fatalf("PUT %+v got %d want %d", definitions, got, want)
		}
	}
	var roots []sdk.Route
	if got := e.req(user, "GET", routeEndpoint, nil, &roots).StatusCode; got != 200 || len(roots) != 7 {
		t.Fatal(got, roots)
	}
	defaults := map[string]string{
		"explorer": "explorer", "item": "issue", "agent": "agent", "node": "node",
		"model": "model", "asset": "asset", "page": "page",
	}
	for _, r := range roots {
		if r.Path != defaults[r.Module] || len(r.Aliases) != 0 {
			t.Fatalf("unexpected default ID or history: %+v", r)
		}
		if r.SupportsCategory != (r.Module != "explorer" && r.Module != "model") || r.Path == "" {
			t.Fatal(r)
		}
	}
	service := e.st.RouterService
	ctx := context.Background()
	for legacy, want := range map[string]string{"explore": "explorer", "items": "issue", "item": "issue", "issues": "issue", "agents": "agent", "models": "model", "assets": "asset", "pages": "page"} {
		r, ok := service.Resolve(ctx, "default", legacy)
		if !ok || r.Path != want || len(r.Aliases) != 0 {
			t.Fatal(legacy, r)
		}
	}
	agent := sdk.RouteDefinition{Module: "agent", Name: "助手", Path: "agents"}
	change(200, agent)
	if r, ok := service.Resolve(ctx, "default", "agent"); !ok || r.Path != "agent" || len(r.Aliases) != 0 {
		t.Fatal(r)
	}
	for _, id := range []string{"bot", "helper", "bot"} {
		agent.Path = id
		change(200, agent)
	}
	for _, id := range []string{"agents", "agent", "bot", "helper"} {
		r, ok := service.Resolve(ctx, "default", id)
		if !ok || r.Path != "bot" || !slices.Equal(r.Aliases, []string{"agent", "helper"}) {
			t.Fatal(id, r)
		}
	}
	change(200, sdk.RouteDefinition{Module: "agent"})
	if r, ok := service.Resolve(ctx, "default", "bot"); !ok || r.Path != "agent" || !slices.Equal(r.Aliases, []string{"helper", "bot"}) {
		t.Fatal(r)
	}
	change(400, sdk.RouteDefinition{Module: "page", Path: "bot"})
	item := sdk.RouteDefinition{Module: "item", Name: "工单", Path: "ticket", Icon: "inbox"}
	bug := sdk.RouteDefinition{Module: "item", Name: "缺陷", Category: "bug", Icon: "bug"}
	other := sdk.RouteDefinition{Module: "item", Name: "需求", Category: "feature"}
	if got := e.code(user, "PUT", routeEndpoint, sdk.UpdateRoutes{Routes: []sdk.RouteDefinition{item}}); got != 403 {
		t.Fatal(got)
	}
	change(200, item, bug, other, sdk.RouteDefinition{Module: "model", Path: "engines", Icon: "cpu"}, sdk.RouteDefinition{Module: "explorer", Path: "chat", Icon: "orbit"})
	for _, bad := range []sdk.RouteDefinition{
		{Module: "model", Category: "bug", Name: "Bug"}, {Module: "explorer", Category: "bug", Name: "Bug"},
		{Module: "page", Category: "a/b", Name: "Bug"}, {Module: "item", Category: "unnamed"},
		{Module: "node", Icon: "invalid-icon-id"}, {Module: "node", Path: "ticket"}, {Module: "asset", Path: "item"}, {Module: "agent", Path: "settings"},
	} {
		change(400, bad)
	}
	item.Path = "tasks"
	bug.Path = "bugs"
	change(200, item, bug)
	bug.Path = "defects"
	change(200, bug)
	change(400, sdk.RouteDefinition{Module: "agent", Path: "ticket"})
	change(400, sdk.RouteDefinition{Module: "node", Path: "bugs"})
	change(400, sdk.RouteDefinition{Module: "node", Path: "hosts"}, sdk.RouteDefinition{Module: "agent", Path: "hosts"})
	for _, path := range []string{"items", "item", "issue", "issues", "ticket", "tasks"} {
		r, ok := service.Resolve(ctx, "default", path)
		if !ok || r.Path != "tasks" || r.Icon != "inbox" || r.Category != "" || !slices.Equal(r.Aliases, []string{"issue", "ticket"}) {
			t.Fatal(path, r)
		}
	}
	for _, path := range []string{"hosts", "feature", "bug"} {
		if _, ok := service.Resolve(ctx, "default", path); ok {
			t.Fatal("unexpected web path", path)
		}
	}
	if _, ok := service.Resolve(ctx, "other", "ticket"); ok {
		t.Fatal("alias crossed namespaces")
	}
	bug.Path = ""
	change(200, bug)
	if r, ok := service.Resolve(ctx, "default", "bugs"); !ok || r.Category != "bug" || r.Path != "" || r.Icon != "bug" || !slices.Contains(r.Aliases, "defects") {
		t.Fatal(r)
	}
	if e.code(user, "DELETE", routeEndpoint+"/item/bug", nil) != 403 || e.code(admin, "DELETE", routeEndpoint+"/item/bug", nil) != 204 {
		t.Fatal("category removal")
	}
}

func TestItemCategoryScopeAndViews(t *testing.T) {
	e := newEnv(t, Config{})
	_, admin := e.user("route-admin", sdk.RoleAdmin)
	_, member := e.user("route-member", sdk.RoleUser)
	const base = "/api/workspaces/default/"
	const items = base + "items"
	const views = base + "views"
	const category = routeEndpoint + "/item/bug"
	if got := e.code(admin, "PUT", routeEndpoint, `{"routes":[{"module":"item","category":"bug","name":"缺陷"},{"module":"page","category":"web","name":"网站"}]}`); got != 200 {
		t.Fatal(got)
	}
	for _, key := range []string{"web", "unknown", "BUG"} {
		if got := e.code(admin, "POST", items, sdk.CreateItemRequest{Title: "bad", Category: key}); got != 400 {
			t.Fatal(key, got)
		}
	}
	var detail sdk.ItemDetail
	if got := e.req(admin, "POST", items, sdk.CreateItemRequest{Title: "A", Category: "bug"}, &detail).StatusCode; got != 201 || detail.Item.Category != "bug" {
		t.Fatal(got, detail)
	}
	if got := e.code(admin, "POST", items, sdk.CreateItemRequest{Title: "B"}); got != 201 {
		t.Fatal(got)
	}
	filters := url.QueryEscape(`[[{"field":"status","value":"open"}],[{"field":"status","value":"closed"}]]`)
	var page sdk.ItemPage
	if got := e.req(member, "GET", items+"?category=bug&filters="+filters, nil, &page).StatusCode; got != 200 || len(page.Items) != 1 || page.Items[0].ID != detail.Item.ID {
		t.Fatal(got, page)
	}
	if got := e.req(member, "GET", items, nil, &page).StatusCode; got != 200 || len(page.Items) != 2 {
		t.Fatal(got, page)
	}
	if got := e.code(member, "GET", items+"?category=bug&category=unknown", nil); got != 400 {
		t.Fatal(got)
	}
	if got := e.code(admin, "DELETE", category, nil); got != 409 {
		t.Fatal(got)
	}
	path := fmt.Sprintf("%s/%d/category", items, detail.Item.ID)
	if got := e.code(member, "PUT", path, sdk.SetCategory{}); got != 404 {
		t.Fatal("non-owner moved item", got)
	}
	if got := e.code(admin, "PUT", path, sdk.SetCategory{Category: "web"}); got != 400 {
		t.Fatal(got)
	}
	if got := e.code(admin, "PUT", path, sdk.SetCategory{}); got != 204 {
		t.Fatal(got)
	}
	var saved sdk.View
	if got := e.req(member, "POST", views, `{"kind":"item","name":"A","category":"bug","config":{"layout":"list","filters":[]}}`, &saved).StatusCode; got != 201 || saved.Category != "bug" {
		t.Fatal(got, saved)
	}
	var list []sdk.View
	if got := e.req(member, "GET", views+"?kind=item", nil, &list).StatusCode; got != 200 || len(list) != 0 {
		t.Fatal(got, list)
	}
	if got := e.req(member, "GET", views+"?kind=item&category=bug", nil, &list).StatusCode; got != 200 || len(list) != 1 {
		t.Fatal(got, list)
	}
	if got := e.code(admin, "DELETE", category, nil); got != 409 {
		t.Fatal(got)
	}
	if got := e.code(member, "DELETE", views+"/"+saved.Key, nil); got != 204 {
		t.Fatal(got)
	}
	if got := e.code(admin, "DELETE", category, nil); got != 204 {
		t.Fatal(got)
	}
}

func TestResourceCategories(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	e := f.e
	_, admin := e.user("route-admin", sdk.RoleAdmin)
	_, other := e.user("other", sdk.RoleUser)
	const base = "/api/workspaces/default/"
	var routes []sdk.RouteDefinition
	for _, k := range []string{"node", "agent", "asset", "page"} {
		routes = append(routes, sdk.RouteDefinition{Module: k, Category: "qa", Name: "QA"})
	}
	if got := e.code(admin, "PUT", routeEndpoint, sdk.UpdateRoutes{Routes: routes}); got != 200 {
		t.Fatal(got)
	}
	var assets []sdk.Asset
	e.req(admin, "GET", base+"assets", nil, &assets)
	builtin := slices.IndexFunc(assets, func(a sdk.Asset) bool { return a.Code == "agentuse" })
	if builtin < 0 || e.code(admin, "PUT", base+"assets/"+assets[builtin].ID+"/category", sdk.SetCategory{Category: "qa"}) != 404 {
		t.Fatal("system asset must remain read-only")
	}
	client := sdk.New(e.ts.URL, f.token)
	asset, err := client.PublishAsset(context.Background(), "", "", 0, sdk.AssetUpload{Category: "qa", Kind: "file", Filename: "test.txt"}, strings.NewReader("test"))
	if err != nil || asset.Category != "qa" {
		t.Fatal(asset, err)
	}
	if got := e.code(f.token, "POST", base+"pages", sdk.PageInput{Name: "report", Title: "Report", Source: `export default "ok"`, Category: "qa"}); got != 201 {
		t.Fatal(got)
	}
	for _, r := range []struct{ module, id string }{{"asset", asset.ID}, {"device", f.d.ID}, {"agent", f.agent}, {"page", "report"}} {
		t.Run(r.module, func(t *testing.T) {
			root := base + r.module + "s"
			module := r.module
			if module == "device" {
				module = "node"
			}
			path := root + "/" + r.id + "/category"
			if r.module == "device" || r.module == "agent" {
				if got := e.code(f.token, "PUT", path, sdk.SetCategory{Category: "qa"}); got != 204 {
					t.Fatal(got)
				}
			}
			list := func(user string, want int) {
				t.Helper()
				var result []struct {
					Category string `json:"category"`
				}
				got := e.req(user, http.MethodGet, root+"?category=qa", nil, &result).StatusCode
				if got != 200 || len(result) != want || want > 0 && result[0].Category != "qa" {
					t.Fatal(got, result)
				}
			}
			list(f.token, 1)
			list(other, 0)
			if got := e.code(admin, "DELETE", routeEndpoint+"/"+module+"/qa", nil); got != 409 {
				t.Fatal(got)
			}
			if got := e.code(f.token, "PUT", path, sdk.SetCategory{}); got != 204 {
				t.Fatal(got)
			}
			list(f.token, 0)
			if got := e.code(admin, "DELETE", routeEndpoint+"/"+module+"/qa", nil); got != 204 {
				t.Fatal(got)
			}
		})
	}
}
