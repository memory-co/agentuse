package controller

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestCatalogResourcesUseWorkspaceAndConversationAccess(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	_, adminToken := e.user("catalog-admin", sdk.RoleAdmin)
	member, memberToken := e.user("catalog-member", sdk.RoleUser)
	ctx := context.Background()
	admin := sdk.New(e.ts.URL, adminToken)
	regular := sdk.New(e.ts.URL, memberToken)
	team, err := admin.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Catalog"})
	if err != nil {
		t.Fatal(err)
	}
	teamPath := "/api/workspaces/" + team.ID
	if status := e.code(adminToken, "PUT", teamPath+"/members/"+member.ID, sdk.WorkspaceMemberRequest{Role: "user"}); status != 204 {
		t.Fatal(status)
	}
	admin, regular = admin.WithWorkspace(team.ID), regular.WithWorkspace(team.ID)
	conversation, err := admin.CreateConversation(ctx, "", sdk.CreateConversationRequest{Title: "Private evidence"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := admin.UploadAttachment(ctx, "", conversation.Conversation.ID, "evidence.txt", strings.NewReader("evidence"))
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []sdk.CreateAssetReference{
		{Kind: "repository", Name: "Repository", URL: "https://example.test/repository"},
		{Kind: "artifact", ConversationID: conversation.Conversation.ID, AttachmentID: file.ID},
	} {
		var saved sdk.AssetReference
		if err := admin.Request(ctx, "", "POST", "/api/assets", input, &saved); err != nil || saved.ID == "" {
			t.Fatal(saved, err)
		}
		if input.Kind == "artifact" {
			if err := regular.Request(ctx, "", "POST", "/api/assets", input, nil); !sdk.IsStatus(err, 404) {
				t.Fatal(err)
			}
		}
	}
	var visible []sdk.AssetReference
	if err := regular.Request(ctx, "", "GET", "/api/assets", nil, &visible); err != nil || len(visible) != 1 || visible[0].Kind != "repository" {
		t.Fatal(visible, err)
	}
	if err := regular.Request(ctx, "", "DELETE", "/api/assets/"+visible[0].ID, nil, nil); !sdk.IsStatus(err, 404) {
		t.Fatal(err)
	}
	if err := sdk.New(e.ts.URL, adminToken).Request(ctx, "", "GET", "/api/assets", nil, &visible); err != nil || len(visible) != 0 {
		t.Fatal(visible, err)
	}

	for _, public := range []bool{false, true} {
		var view sdk.View
		request := sdk.SaveView{Kind: sdk.ViewKindIssue, Name: "View", Public: public,
			Config: json.RawMessage(`{"scope":"mine","status":"open","layout":"board","execution":"waiting"}`)}
		if err := admin.Request(ctx, "", "POST", "/api/views", request, &view); err != nil || view.Kind != sdk.ViewKindIssue {
			t.Fatal(view, err)
		}
	}
	var views []sdk.View
	if err := regular.Request(ctx, "", "GET", "/api/views?kind=issue", nil, &views); err != nil || len(views) != 1 || !views[0].Public {
		t.Fatal(views, err)
	}
	overview := sdk.ExploreOverview{}
	if err := regular.Request(ctx, "", "GET", "/api/explore/overview", nil, &overview); err != nil || len(overview.Conversations) != 0 || len(overview.Activity) != 26*7 {
		t.Fatal(overview, err)
	}
}
