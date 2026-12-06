package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestIssueConversationLifecycleAndBodyVersions(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	_, outsider := f.e.user("issue-outsider", sdk.RoleUser)
	create := func(title string) sdk.IssueDetail {
		t.Helper()
		conversation, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Title: title})
		if err != nil || conversation.Conversation.IssueID != 0 {
			t.Fatal(conversation, err)
		}
		var out sdk.IssueDetail
		if status := f.e.req(f.token, http.MethodPost, "/api/issues", sdk.CreateIssueRequest{Title: title, Body: "Original scope", ConversationID: conversation.Conversation.ID}, &out).StatusCode; status != 201 {
			t.Fatalf("create issue: %d", status)
		}
		if out.Issue.ID < 10000000 || out.Issue.ID > 99999999 || out.Issue.Status != "open" || out.Body.Version != 1 {
			t.Fatal(out)
		}
		return out
	}
	root := create("First item")
	other := create("Related item")
	path := fmt.Sprintf("/api/issues/%d", root.Issue.ID)
	v, err := human.GetConversation(ctx, "", other.Issue.ConversationID)
	if err != nil || v.Conversation.Mode != "collaborative" || v.Conversation.ParentConversationID != "" || v.Conversation.IssueID != other.Issue.ID {
		t.Fatalf("related item must retain its own conversation: %+v %v", v, err)
	}
	otherPath := fmt.Sprintf("/api/issues/%d", other.Issue.ID)
	link := path + fmt.Sprintf("/relations/%d", other.Issue.ID)
	reverse := otherPath + fmt.Sprintf("/relations/%d", root.Issue.ID)
	for _, endpoint := range []string{link, reverse} {
		if status := f.e.code(f.token, "PUT", endpoint, nil); status != 204 {
			t.Fatal(status)
		}
	}
	var list []sdk.Issue
	if status := f.e.req(f.token, "GET", path+"/relations", nil, &list).StatusCode; status != 200 || len(list) != 1 || list[0].ID != other.Issue.ID {
		t.Fatal(status, list)
	}
	if status := f.e.code(f.token, "DELETE", reverse, nil); status != 204 {
		t.Fatal(status)
	}
	if status := f.e.req(f.token, "GET", path+"/relations", nil, &list).StatusCode; status != 200 || len(list) != 0 {
		t.Fatal(status, list)
	}
	if status := f.e.code(f.token, "PUT", link, nil); status != 204 {
		t.Fatal(status)
	}
	if status := f.e.code(outsider, "GET", path, nil); status != 404 {
		t.Fatal(status)
	}
	edit, err := human.EditIssueBody(ctx, root.Issue.ID, sdk.IssueBodyRequest{BaseVersion: 1, Body: "Confirmed scope"})
	if err != nil || edit.Version != 2 {
		t.Fatal(edit, err)
	}
	if _, err = human.EditIssueBody(ctx, root.Issue.ID, sdk.IssueBodyRequest{BaseVersion: 1, Body: "Stale scope"}); !sdk.IsStatus(err, 409) {
		t.Fatal(err)
	}
	old, err := human.GetIssueVersion(ctx, root.Issue.ID, 1)
	if err != nil || old.Body != "Original scope" {
		t.Fatal(old, err)
	}
	convPath := "/api/conversations/" + root.Issue.ConversationID
	if status := f.e.code(f.token, "POST", convPath+"/resolve", nil); status != 200 {
		t.Fatal(status)
	}
	v, err = human.GetConversation(ctx, "", root.Issue.ConversationID)
	if err != nil || v.Conversation.IssueStatus != "closed" || v.Conversation.Status != "idle" {
		t.Fatal(v, err)
	}
	if _, err = human.SendMessage(ctx, "", root.Issue.ConversationID, sdk.MessageRequest{Prompt: "Must explicitly reopen", ToAgentIDs: []string{f.agent}}); !sdk.IsStatus(err, 409) {
		t.Fatal(err)
	}
	if _, err = human.SendMessage(ctx, "", root.Issue.ConversationID, sdk.MessageRequest{Prompt: "A note"}); err != nil {
		t.Fatal(err)
	}
	detail, err := human.GetIssue(ctx, root.Issue.ID)
	if err != nil || detail.Issue.Status != "closed" || detail.Body.Version != 2 {
		t.Fatal(detail, err)
	}
	if status := f.e.code(f.token, "POST", path+"/reopen", nil); status != 200 {
		t.Fatal(status)
	}
	current, err := human.GetIssue(ctx, other.Issue.ID)
	if err != nil || current.Issue.Status != "open" {
		t.Fatal(current, err)
	}
	if status := f.e.code(f.token, "DELETE", path, nil); status != 204 {
		t.Fatal(status)
	}
	if status := f.e.code(f.token, "GET", convPath, nil); status != 404 {
		t.Fatal(status)
	}
	if status := f.e.code(f.token, "GET", path, nil); status != 404 {
		t.Fatal(status)
	}
	current, err = human.GetIssue(ctx, other.Issue.ID)
	if err != nil || current.Issue.Status != "open" {
		t.Fatal(current, err)
	}
	if status := f.e.req(f.token, "GET", otherPath+"/relations", nil, &list).StatusCode; status != 200 || len(list) != 0 {
		t.Fatal(status, list)
	}
	var archived models.Issue
	if err := f.e.st.DB.Take(&archived, "issue_id=?", root.Issue.ID).Error; err != nil || archived.DeletedAt == nil ||
		archived.ConversationID != root.Issue.ConversationID {
		t.Fatal(err, archived)
	}
	var versions, relations int64
	if err := f.e.st.DB.Model(&models.IssueVersion{}).Where("issue_id=?", root.Issue.ID).Count(&versions).Error; err != nil || versions != 2 {
		t.Fatal(err, versions)
	}
	if err := f.e.st.DB.Model(&models.ItemRelation{}).Where("item_id=? AND related_item_id=?", min(root.Issue.ID, other.Issue.ID), max(root.Issue.ID, other.Issue.ID)).
		Count(&relations).Error; err != nil || relations != 1 {
		t.Fatal(err, relations)
	}

}

func TestIssueUpdateRequiresCoordinatorAndKeepsStableIdentity(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	root, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Prompt: "Confirm installation", ToAgentIDs: []string{f.agent}})
	if err != nil || root.Conversation.IssueID != 0 {
		t.Fatal(root, err)
	}
	var issue sdk.IssueDetail
	if status := f.e.req(f.token, "POST", "/api/issues", sdk.CreateIssueRequest{Title: "Confirm installation", ConversationID: root.Conversation.ID}, &issue).StatusCode; status != 201 {
		t.Fatal(status)
	}
	id := issue.Issue.ID

	independent, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Title: "Independent"})
	if err != nil {
		t.Fatal(err)
	}
	update := sdk.IssueUpdateRequest{Summary: "Installation verified", MessageIDs: []string{root.Message.ID}}
	if _, err := human.PublishIssueUpdate(ctx, id, "", update); !sdk.IsStatus(err, 403) {
		t.Fatal(err)
	}
	other, err := human.SendMessage(ctx, "", f.conversation.ID, sdk.MessageRequest{Prompt: "Foreign evidence"})
	if err != nil {
		t.Fatal(err)
	}
	input, err := f.e.st.RunService.DispatchMessage(ctx, f.d)
	if err != nil || input.MessageID != root.Message.ID {
		t.Fatal(input.MessageID, err)
	}
	runID := uuid.NewString()
	report := func(seq int64, fields map[string]any) {
		t.Helper()
		event, _ := json.Marshal(fields)
		err := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{AccessToken: input.Access.Token, ConversationID: input.ConversationID, MessageID: input.MessageID, AgentID: input.AgentID, AgentVersionID: input.AgentVersionID, Revision: "test", SessionID: "issue-session", Seq: seq, Event: event})
		if err != nil {
			t.Fatal(err)
		}
	}
	report(1, map[string]any{"type": "accepted", "run_id": runID, "input_id": "issue-input", "text": input.Content})
	coordinator := sdk.New(f.e.ts.URL, input.Access.Token)
	coordinator.Source = &sdk.ConversationSource{ConversationID: input.ConversationID, AgentID: input.AgentID, SessionID: "issue-session", RunID: runID}
	var foreign sdk.IssueDetail
	if status := f.e.req(f.token, "POST", "/api/issues", sdk.CreateIssueRequest{Title: "Independent", ConversationID: independent.Conversation.ID}, &foreign).StatusCode; status != 201 {
		t.Fatal(status)
	}
	if _, err := coordinator.GetIssue(ctx, foreign.Issue.ID); !sdk.IsStatus(err, 403) {
		t.Fatal(err)
	}
	detail, err := coordinator.GetConversationIssue(ctx, root.Conversation.ID)
	if err != nil || detail.Issue.ID != id {
		t.Fatal(detail, err)
	}
	if _, err := coordinator.PublishIssueUpdate(ctx, id, "", sdk.IssueUpdateRequest{Summary: "Missing source"}); !sdk.IsStatus(err, 400) {
		t.Fatal(err)
	}
	if _, err := coordinator.PublishIssueUpdate(ctx, id, "", sdk.IssueUpdateRequest{Summary: "Wrong source", MessageIDs: []string{other.Message.ID}}); !sdk.IsStatus(err, 404) {
		t.Fatal(err)
	}
	result, err := coordinator.PublishIssueUpdate(ctx, id, "", update)
	if err != nil || result.PublishedBy != f.agent || len(result.Sources) != 1 || result.Sources[0].MessageID != root.Message.ID {
		t.Fatal(result, err)
	}
	update.Summary = "Installation and restart verified"
	revised, err := coordinator.PublishIssueUpdate(ctx, id, result.ID, update)
	if err != nil || revised.ID != result.ID || revised.PublishedAt != result.PublishedAt || revised.Summary != update.Summary {
		t.Fatal(revised, err)
	}
	page, err := human.ListIssueUpdates(ctx, id, 0)
	if err != nil || len(page.Items) != 1 || page.Items[0].Summary != update.Summary || page.Items[0].Sources[0].Preview != "Confirm installation" {
		t.Fatal(page, err)
	}
	report(2, map[string]any{"type": "result", "run_id": runID, "input_ids": []string{"issue-input"}, "status": "completed", "output": "Done"})
	if _, err = coordinator.PublishIssueUpdate(ctx, id, result.ID, update); !sdk.IsStatus(err, 403) {
		t.Fatal(err)
	}
	detail, err = human.GetIssue(ctx, id)
	if err != nil || detail.Body.Version != 1 {
		t.Fatal(detail, err)
	}
}

func TestIssueOptionalBindingIsExclusive(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	createIssue := func(title string) sdk.IssueDetail {
		t.Helper()
		var out sdk.IssueDetail
		if status := f.e.req(f.token, "POST", "/api/issues", sdk.CreateIssueRequest{Title: title}, &out).StatusCode; status != 201 || out.Issue.ConversationID != "" {
			t.Fatal(status, out)
		}
		return out
	}
	one, two := createIssue("Independent Issue"), createIssue("Other Issue")
	createConversation := func(mode string) string {
		t.Helper()
		out, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Title: "Independent conversation", Mode: mode})
		if err != nil || out.Conversation.IssueID != 0 {
			t.Fatal(out, err)
		}
		return out.Conversation.ID
	}
	first, second := createConversation("single"), createConversation("collaborative")
	bind := func(issue int64, conversation string) int {
		return f.e.code(f.token, "PUT", fmt.Sprintf("/api/issues/%d/conversation", issue), sdk.BindIssueConversation{ConversationID: conversation})
	}

	// Two concurrent requests using different Issue rows must still have a single winner.
	results := make(chan int, 2)
	go func() { results <- bind(one.Issue.ID, first) }()
	go func() { results <- bind(two.Issue.ID, first) }()
	a, b := <-results, <-results
	if !((a == 200 && b == 409) || (a == 409 && b == 200)) {
		t.Fatal(a, b)
	}
	winner, err := human.GetConversationIssue(ctx, first)
	if err != nil || winner.Issue.ConversationID != first {
		t.Fatal(winner, err)
	}
	if status := bind(winner.Issue.ID, first); status != 200 {
		t.Fatal(status)
	}
	if status := bind(winner.Issue.ID, second); status != 409 {
		t.Fatal(status)
	}
	other, err := human.GetConversation(ctx, "", second)
	if err != nil || other.Conversation.IssueID != 0 {
		t.Fatal(other, err)
	}
}
