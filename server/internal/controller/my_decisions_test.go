package controller

import (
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
}
