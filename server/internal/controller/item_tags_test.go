package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestItemTagsAndWorkspaceFilters(t *testing.T) {
	e := newEnv(t, Config{})
	_, adminToken := e.user("tag-admin", sdk.RoleAdmin)
	follower, followerToken := e.user("tag-follower", sdk.RoleUser)
	ctx := context.Background()
	admin := sdk.New(e.ts.URL, adminToken)
	reader := sdk.New(e.ts.URL, followerToken)

	create := func(client *sdk.Client, title string) int64 {
		t.Helper()
		data, err := client.CreateIssue(ctx, sdk.CreateIssueRequest{Title: title})
		if err != nil || data.Issue.Tags == nil || len(data.Issue.Tags) != 0 {
			t.Fatal(data, err)
		}
		return data.Issue.ID
	}
	first := create(admin, "First")
	second := create(admin, "Second")
	const path = "/api/workspaces/default/issue"
	tag, err := admin.AddItemTag(ctx, first, "  Frontend  ")
	if err != nil || tag.Name != "Frontend" || !sdk.ValidItemTagID(tag.ID) {
		t.Fatal(tag, err)
	}
	for _, id := range []int64{first, second} {
		reused, err := admin.AddItemTag(ctx, id, "frontend")
		if err != nil || reused != tag {
			t.Fatal(reused, err)
		}
	}
	priority, err := admin.AddItemTag(ctx, first, "优先")
	if err != nil {
		t.Fatal(err)
	}
	detail, err := admin.GetIssue(ctx, first)
	if err != nil || len(detail.Issue.Tags) != 2 || detail.Issue.Tags[0] != tag || detail.Issue.Tags[1] != priority {
		t.Fatal(detail, err)
	}
	var tags []sdk.ItemTag
	if code := e.req(followerToken, http.MethodGet, path+"/tags", nil, &tags).StatusCode; code != http.StatusOK || len(tags) != 2 {
		t.Fatal(code, tags)
	}

	filter := func(client *sdk.Client, condition sdk.IssueFilterGroups, want ...int64) {
		t.Helper()
		raw, err := json.Marshal(condition)
		if err != nil {
			t.Fatal(err)
		}
		var page sdk.IssuePage
		if err = client.Request(ctx, "", "GET", path+"?filters="+url.QueryEscape(string(raw)), nil, &page); err != nil {
			t.Fatal(err)
		}
		got := map[int64]bool{}
		for _, item := range page.Items {
			got[item.ID] = true
		}
		if len(got) != len(want) {
			t.Fatalf("filter %s: got %v, want %v", raw, got, want)
		}
		for _, id := range want {
			if !got[id] {
				t.Fatalf("filter %s: got %v, want %v", raw, got, want)
			}
		}
	}
	hasTag := sdk.IssueFilterCondition{Field: "tag", Value: tag.ID}
	hasPriority := sdk.IssueFilterCondition{Field: "tag", Value: priority.ID}
	filter(admin, sdk.IssueFilterGroups{{hasTag}}, first, second)
	filter(admin, sdk.IssueFilterGroups{{hasTag, hasPriority}}, first)
	filter(admin, sdk.IssueFilterGroups{{hasTag, {Field: "status", Value: "closed"}}, {hasPriority}}, first)
	filter(reader, sdk.IssueFilterGroups{{hasTag}}, first, second)

	// Workspace readers can see assignments. Following does not grant edits.
	if err := admin.Request(ctx, "", "PUT", fmt.Sprintf("%s/%d/followers/%s", path, first, follower.ID), sdk.SetItemFollowerRequest{Level: sdk.ItemFollowUpdates}, nil); err != nil {
		t.Fatal(err)
	}
	filter(reader, sdk.IssueFilterGroups{{hasTag}}, first, second)
	if _, err := reader.AddItemTag(ctx, first, "read only"); !sdk.IsStatus(err, http.StatusForbidden) {
		t.Fatal(err)
	}
	if err := reader.RemoveItemTag(ctx, first, tag.ID); !sdk.IsStatus(err, http.StatusForbidden) {
		t.Fatal(err)
	}
	if _, err := admin.AddItemTag(ctx, first, "   "); !sdk.IsStatus(err, http.StatusBadRequest) {
		t.Fatal(err)
	}

	other, err := admin.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Tag workspace"})
	if err != nil {
		t.Fatal(err)
	}
	scoped := admin.WithWorkspace(other.ID)
	otherItem := create(scoped, "Other workspace")
	otherTag, err := scoped.AddItemTag(ctx, otherItem, tag.Name)
	if err != nil || otherTag.ID == tag.ID {
		t.Fatal(otherTag, err)
	}
	catalog, err := scoped.ListItemTags(ctx)
	if err != nil || len(catalog) != 1 || catalog[0] != otherTag {
		t.Fatal(catalog, err)
	}
	filter(admin, sdk.IssueFilterGroups{{{Field: "tag", Value: otherTag.ID}}})
	if err := admin.RemoveItemTag(ctx, first, tag.ID); err != nil {
		t.Fatal(err)
	}
	filter(admin, sdk.IssueFilterGroups{{hasTag}}, second)
	catalog, err = admin.ListItemTags(ctx)
	if err != nil || len(catalog) != 2 {
		t.Fatal(catalog, err)
	}
}
