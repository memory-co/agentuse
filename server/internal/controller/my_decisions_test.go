package controller

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestMyDecisions(t *testing.T) {
	e := newEnv(t, Config{})
	owner, token := e.user("owner", sdk.RoleUser)
	_, member := e.user("member", sdk.RoleUser)
	admin, manager := e.user("manager", sdk.RoleAdmin)
	create := func(row any) {
		t.Helper()
		if err := e.st.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	create(&models.Workspace{ID: "other", Name: "Other", CreatedBy: owner.ID})
	create(&models.WorkspaceMember{WorkspaceID: "other", UserID: owner.ID, Role: "admin"})
	create(&models.WorkspaceMember{WorkspaceID: "other", UserID: admin.ID, Role: "user"})
	for _, id := range []string{"default", "other", "hidden"} {
		create(&models.Conversation{ID: id, WorkspaceID: id, UserID: owner.ID, CreatedBy: owner.ID, Title: "title"})
		create(&models.Decision{WorkspaceID: id, ConversationID: id, RequestID: id, State: "pending", Payload: `{"kind":"permission"}`})
	}
	answer := models.Text(`"allow"`)
	create(&models.Decision{WorkspaceID: "default", ConversationID: "default", RequestID: "answered", State: "replied", AnsweredBy: &owner.ID, Answer: &answer, Payload: "{}"})
	check := func(tok, view string, total int64, n int) sdk.PersonalDecisions {
		t.Helper()
		var out sdk.PersonalDecisions
		if res := e.req(tok, "GET", "/api/me/decisions?view="+view, nil, &out); res.StatusCode != 200 || out.Total != total || len(out.Items) != n {
			t.Fatalf("%s: %d %+v", view, res.StatusCode, out)
		}
		return out
	}
	check(token, "count", 2, 0)
	out := check(token, "pending", 2, 2)
	if out.Items[1].WorkspaceName != "Other" || out.Items[1].Question.RequestID != "other" {
		t.Fatal(out)
	}
	check(member, "pending", 0, 0)
	check(manager, "pending", 1, 1)
	check(manager, "replied", 0, 0)
	check(token, "replied", 1, 1)
	check(token, "all", 3, 3)
	check(token, "all&filters="+url.QueryEscape(`[[{"field":"workspace_id","value":"other"},{"field":"status","value":"pending"}],[{"field":"status","value":"replied"}]]`), 2, 2)
	check(member, "all&filters="+url.QueryEscape(`[[{"field":"status","value":"pending"}]]`), 0, 0)
}

func TestDecisionViewAccountScope(t *testing.T) {
	e := newEnv(t, Config{})
	owner, token := e.user("owner", sdk.RoleUser)
	_, other := e.user("admin", sdk.RoleAdmin)
	for _, row := range []any{&models.Workspace{ID: "second", Name: "Second", CreatedBy: owner.ID}, &models.WorkspaceMember{WorkspaceID: "second", UserID: owner.ID, Role: "admin"}} {
		if err := e.st.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const first = "/api/workspaces/default/views"
	const second = "/api/workspaces/second/views"
	input := sdk.SaveView{Kind: "decision", Name: "Waiting", Config: json.RawMessage(`{"filters":[[{"field":"status","value":"pending"}]]}`)}
	var saved sdk.View
	if res := e.req(token, "POST", first, input, &saved); res.StatusCode != 201 || saved.Key == "" {
		t.Fatalf("create %d %+v", res.StatusCode, saved)
	}
	var row models.View
	if err := e.st.DB.Take(&row, "view_key=?", saved.Key).Error; err != nil || row.WorkspaceID != "" || row.Owner != owner.ID {
		t.Fatalf("unexpected scope %+v %v", row, err)
	}
	input.Public = true
	if e.code(token, "POST", first, input) != 400 {
		t.Fatal("public decision view")
	}
	var views []sdk.View
	if res := e.req(other, "GET", first+"?kind=decision", nil, &views); res.StatusCode != 200 || len(views) != 0 {
		t.Fatal("leaked private views")
	}
	patch := sdk.UpdateViewFilters{Filters: json.RawMessage(`[[{"field":"workspace_id","value":"second"}]]`)}
	if e.req(other, "PATCH", first+"/"+saved.Key, patch, nil, actAsHeader, owner.ID).StatusCode != 404 {
		t.Fatal("impersonated update")
	}
	if e.code(token, "PATCH", second+"/"+saved.Key, patch) != 200 {
		t.Fatal("cross-workspace update")
	}
	if res := e.req(token, "GET", first+"?kind=decision", nil, &views); res.StatusCode != 200 || len(views) != 1 || !strings.Contains(string(views[0].Config), "second") {
		t.Fatalf("updated views %+v", views)
	}
	if e.code(other, "DELETE", first+"/"+saved.Key, nil) != 404 || e.code(token, "DELETE", second+"/"+saved.Key, nil) != 204 {
		t.Fatal("delete scope")
	}
}
