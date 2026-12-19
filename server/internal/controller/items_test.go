package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestItemFilterGroups(t *testing.T) {
	e := newEnv(t, Config{})
	admin, adminToken := e.user("filter-admin", sdk.RoleAdmin)
	member, memberToken := e.user("filter-member", sdk.RoleUser)
	const path = "/api/workspaces/default/items"
	create := func(token, title string) int64 {
		t.Helper()
		var out sdk.ItemDetail
		if status := e.req(token, http.MethodPost, path, sdk.CreateItemRequest{Title: title}, &out).StatusCode; status != http.StatusCreated {
			t.Fatalf("create item: %d", status)
		}
		return out.Item.ID
	}
	closed := create(adminToken, "Closed item from admin")
	otherOpen := create(adminToken, "Open item from admin")
	open := create(memberToken, "Open item from member")
	closedPath := fmt.Sprintf("%s/%d", path, closed)
	if status := e.code(adminToken, http.MethodPost, closedPath+"/close", nil); status != http.StatusOK {
		t.Fatalf("close item: %d", status)
	}
	if status := e.code(adminToken, http.MethodPut, closedPath+"/followers/"+member.ID, `{"level":"updates"}`); status != http.StatusNoContent {
		t.Fatalf("add follower: %d", status)
	}
	assertList := func(token string, filters sdk.ItemFilterGroups, want ...int64) {
		t.Helper()
		raw, err := json.Marshal(filters)
		if err != nil {
			t.Fatal(err)
		}
		var page sdk.ItemPage
		if status := e.req(token, http.MethodGet, path+"?filters="+url.QueryEscape(string(raw)), nil, &page).StatusCode; status != http.StatusOK {
			t.Fatalf("list items: %d", status)
		}
		got := make([]int64, 0, len(page.Items))
		for _, item := range page.Items {
			got = append(got, item.ID)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("list with %s = %v, want %v", raw, got, want)
		}
	}
	assertList(adminToken, sdk.ItemFilterGroups{
		{{Field: "created_by", Value: admin.ID}, {Field: "status", Value: "closed"}},
		{{Field: "created_by", Value: member.ID}},
	}, closed, open)
	assertList(memberToken, sdk.ItemFilterGroups{
		{{Field: "status", Value: "open"}},
	}, open, otherOpen)
	assertList(memberToken, sdk.ItemFilterGroups{
		{{Field: "created_by", Value: admin.ID}},
		{{Field: "status", Value: "open"}},
	}, closed, open, otherOpen)
	for _, query := range []string{"execution=waiting", "conversation_member=" + admin.ID} {
		if status := e.code(adminToken, http.MethodGet, path+"?"+query, nil); status != http.StatusBadRequest {
			t.Errorf("list with %s: %d, want 400", query, status)
		}
	}
	for _, raw := range []string{
		`[[]]`, `[[{"field":"status","value":"waiting"}]]`, `[[{"field":"author","value":"admin"}]]`,
		`[[{"field":"execution","value":"waiting"}]]`, `[[{"field":"conversation_member","value":"` + admin.ID + `"}]]`,
	} {
		if status := e.code(adminToken, http.MethodGet, path+"?filters="+url.QueryEscape(raw), nil); status != http.StatusBadRequest {
			t.Errorf("list with %s: %d, want 400", raw, status)
		}
	}
}

func TestItemConversationLifecycleAndBodyVersions(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	_, outsider := f.e.user("item-outsider", sdk.RoleUser)
	create := func(title string) sdk.ItemDetail {
		t.Helper()
		conversation, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Title: title})
		if err != nil || conversation.Conversation.ItemID != 0 {
			t.Fatal(conversation, err)
		}
		var out sdk.ItemDetail
		if status := f.e.req(f.token, http.MethodPost, "/api/items", sdk.CreateItemRequest{Title: title, Body: "Original scope", ConversationID: conversation.Conversation.ID}, &out).StatusCode; status != 201 {
			t.Fatalf("create item: %d", status)
		}
		if out.Item.ID < 10000000 || out.Item.ID > 99999999 || out.Item.Status != "open" || out.Body.Version != 1 {
			t.Fatal(out)
		}
		return out
	}
	root := create("First item")
	other := create("Related item")
	path := fmt.Sprintf("/api/items/%d", root.Item.ID)
	v, err := human.GetConversation(ctx, "", other.Item.ConversationID)
	if err != nil || v.Conversation.Mode != "collaborative" || v.Conversation.ParentConversationID != "" || v.Conversation.ItemID != other.Item.ID {
		t.Fatalf("related item must retain its own conversation: %+v %v", v, err)
	}
	otherPath := fmt.Sprintf("/api/items/%d", other.Item.ID)
	link := path + fmt.Sprintf("/relations/%d", other.Item.ID)
	reverse := otherPath + fmt.Sprintf("/relations/%d", root.Item.ID)
	for _, endpoint := range []string{link, reverse} {
		if status := f.e.code(f.token, "PUT", endpoint, nil); status != 204 {
			t.Fatal(status)
		}
	}
	var list []sdk.Item
	if status := f.e.req(f.token, "GET", path+"/relations", nil, &list).StatusCode; status != 200 || len(list) != 1 || list[0].ID != other.Item.ID {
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
	if status := f.e.code(outsider, "GET", path, nil); status != 200 {
		t.Fatal(status)
	}
	edit, err := human.EditItemBody(ctx, root.Item.ID, sdk.ItemBodyRequest{BaseVersion: 1, Body: "Confirmed scope"})
	if err != nil || edit.Version != 2 {
		t.Fatal(edit, err)
	}
	if _, err = human.EditItemBody(ctx, root.Item.ID, sdk.ItemBodyRequest{BaseVersion: 1, Body: "Stale scope"}); !sdk.IsStatus(err, 409) {
		t.Fatal(err)
	}
	old, err := human.GetItemVersion(ctx, root.Item.ID, 1)
	if err != nil || old.Body != "Original scope" {
		t.Fatal(old, err)
	}
	convPath := "/api/conversations/" + root.Item.ConversationID
	if status := f.e.code(f.token, "POST", convPath+"/resolve", nil); status != 200 {
		t.Fatal(status)
	}
	v, err = human.GetConversation(ctx, "", root.Item.ConversationID)
	if err != nil || v.Conversation.ItemStatus != "closed" || v.Conversation.Status != "idle" {
		t.Fatal(v, err)
	}
	if _, err = human.SendMessage(ctx, "", root.Item.ConversationID, sdk.MessageRequest{Prompt: "Must explicitly reopen", ToAgentIDs: []string{f.agent}}); !sdk.IsStatus(err, 409) {
		t.Fatal(err)
	}
	if _, err = human.SendMessage(ctx, "", root.Item.ConversationID, sdk.MessageRequest{Prompt: "A note"}); err != nil {
		t.Fatal(err)
	}
	detail, err := human.GetItem(ctx, root.Item.ID)
	if err != nil || detail.Item.Status != "closed" || detail.Body.Version != 2 {
		t.Fatal(detail, err)
	}
	if status := f.e.code(f.token, "POST", path+"/reopen", nil); status != 200 {
		t.Fatal(status)
	}
	current, err := human.GetItem(ctx, other.Item.ID)
	if err != nil || current.Item.Status != "open" {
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
	current, err = human.GetItem(ctx, other.Item.ID)
	if err != nil || current.Item.Status != "open" {
		t.Fatal(current, err)
	}
	if status := f.e.req(f.token, "GET", otherPath+"/relations", nil, &list).StatusCode; status != 200 || len(list) != 0 {
		t.Fatal(status, list)
	}
	var archived models.Item
	if err := f.e.st.DB.Take(&archived, "item_id=?", root.Item.ID).Error; err != nil || archived.DeletedAt == nil ||
		archived.ConversationID != root.Item.ConversationID {
		t.Fatal(err, archived)
	}
	var versions, relations int64
	if err := f.e.st.DB.Model(&models.ItemVersion{}).Where("item_id=?", root.Item.ID).Count(&versions).Error; err != nil || versions != 2 {
		t.Fatal(err, versions)
	}
	if err := f.e.st.DB.Model(&models.ItemRelation{}).Where("item_id=? AND related_item_id=?", min(root.Item.ID, other.Item.ID), max(root.Item.ID, other.Item.ID)).
		Count(&relations).Error; err != nil || relations != 1 {
		t.Fatal(err, relations)
	}

}

func TestItemUpdateRequiresCoordinatorAndKeepsStableIdentity(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	root, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Prompt: "Confirm installation", ToAgentIDs: []string{f.agent}})
	if err != nil || root.Conversation.ItemID != 0 {
		t.Fatal(root, err)
	}
	var item sdk.ItemDetail
	if status := f.e.req(f.token, "POST", "/api/items", sdk.CreateItemRequest{Title: "Confirm installation", ConversationID: root.Conversation.ID}, &item).StatusCode; status != 201 {
		t.Fatal(status)
	}
	id := item.Item.ID

	updateFollower, updateToken := f.e.user("updates-follower", sdk.RoleUser)
	conversationFollower, conversationToken := f.e.user("conversation-follower", sdk.RoleUser)
	itemPath := fmt.Sprintf("/api/workspaces/default/items/%d", id)
	conversationPath := "/api/conversations/" + root.Conversation.ID
	status := func(token, method, path string, body any, want int) {
		t.Helper()
		if got := f.e.code(token, method, path, body); got != want {
			t.Fatalf("%s %s: status %d; want %d", method, path, got, want)
		}
	}
	inbox := func(token string, updates, messages int64) map[sdk.ItemFollowLevel]sdk.ItemInboxEntry {
		t.Helper()
		var entries []sdk.ItemInboxEntry
		got := f.e.req(token, "GET", "/api/workspaces/default/items/inbox", nil, &entries).StatusCode
		rows := map[sdk.ItemFollowLevel]sdk.ItemInboxEntry{}
		for _, entry := range entries {
			if entry.ItemID != id {
				t.Fatal(entry)
			}
			rows[entry.Kind] = entry
		}
		if got != 200 || len(entries) != len(rows) || rows[sdk.ItemFollowUpdates].ActivitySeq != updates ||
			rows[sdk.ItemFollowConversation].ActivitySeq != messages {
			t.Fatalf("inbox: %d %+v; want %d Update and %d conversation activities", got, entries, updates, messages)
		}
		return rows
	}
	setFollower := func(token, user string, level sdk.ItemFollowLevel, want int) {
		t.Helper()
		status(token, "PUT", itemPath+"/followers/"+user, sdk.SetItemFollowerRequest{Level: level}, want)
	}
	status(updateToken, "GET", itemPath, nil, 200)
	setFollower(f.token, updateFollower.ID, sdk.ItemFollowUpdates, 204)
	status(f.token, "PUT", conversationPath+"/members/"+conversationFollower.ID, nil, 204)
	var memberOnly sdk.ItemPage
	if got := f.e.req(conversationToken, "GET", "/api/items?scope=participating", nil, &memberOnly).StatusCode; got != 200 || len(memberOnly.Items) != 0 {
		t.Fatalf("conversation membership alone matched an item: %d %+v", got, memberOnly)
	}
	setFollower(f.token, conversationFollower.ID, sdk.ItemFollowConversation, 204)
	status(updateToken, "GET", itemPath, nil, 200)
	status(updateToken, "GET", conversationPath, nil, 200)
	status(updateToken, "POST", itemPath+"/close", nil, 403)
	setFollower(updateToken, conversationFollower.ID, sdk.ItemFollowUpdates, 403)
	setFollower(updateToken, updateFollower.ID, "", 400)
	var followers sdk.ItemFollowers
	if got := f.e.req(f.token, "GET", itemPath+"/followers", nil, &followers).StatusCode; got != 200 ||
		len(followers.Followers) != 2 || followers.Creator.UserID != item.Item.CreatedBy || followers.Creator.Name == "" || !followers.CanManage {
		t.Fatal(got, followers, item.Item.CreatedBy)
	}
	var list sdk.ItemPage
	if got := f.e.req(updateToken, "GET", "/api/items?scope=participating", nil, &list).StatusCode; got != 200 ||
		len(list.Items) != 1 || list.Items[0].ID != id || list.Items[0].ConversationID != root.Conversation.ID || list.Items[0].Execution == "" || list.Items[0].CreatedBy != item.Item.CreatedBy {
		t.Fatal(got, list)
	}
	for _, filter := range []struct {
		query string
		want  int
	}{
		{"follower=" + updateFollower.ID, 1},
		{"created_by=" + updateFollower.ID + "&follower=" + updateFollower.ID, 0},
		{"created_by=" + updateFollower.ID + "&follower=" + updateFollower.ID + "&match_any_person=true", 1},
		{"created_by=" + item.Item.CreatedBy + "&follower=" + updateFollower.ID + "&status=open", 1},
		{"follower=" + updateFollower.ID + "&status=closed", 0},
		{"follower=" + conversationFollower.ID, 1},
	} {
		var filtered sdk.ItemPage
		if got := f.e.req(updateToken, "GET", "/api/workspaces/default/items?"+filter.query, nil, &filtered).StatusCode; got != 200 ||
			len(filtered.Items) != filter.want || (filter.want > 0 && filtered.Items[0].ID != id) {
			t.Errorf("item filters %s = %d %+v, want %d matching items", filter.query, got, filtered.Items, filter.want)
		}
	}
	status(updateToken, "GET", "/api/workspaces/default/items?match_any_person=invalid", nil, 400)
	for _, endpoint := range []string{"items/filter-people", "users/filter-people"} {
		var peers []map[string]any
		if got := f.e.req(updateToken, "GET", "/api/workspaces/default/"+endpoint, nil, &peers).StatusCode; got != 200 || len(peers) < 2 {
			t.Fatal(got, peers)
		}
		for _, person := range peers {
			if len(person) != 2 || person["user_id"] == nil || person["name"] == nil {
				t.Fatalf("unexpected fields in workspace filter person: %v", person)
			}
		}
	}
	inbox(updateToken, 0, 0)
	inbox(conversationToken, 0, 0)

	independent, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Title: "Independent"})
	if err != nil {
		t.Fatal(err)
	}
	update := sdk.ItemUpdateRequest{Summary: "Installation verified", MessageIDs: []string{root.Message.ID}}
	if _, err := human.PublishItemUpdate(ctx, id, "", update); !sdk.IsStatus(err, 403) {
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
		err := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{AccessToken: input.Access.Token, ConversationID: input.ConversationID, MessageID: input.MessageID, AgentID: input.AgentID, AgentVersionID: input.AgentVersionID, Revision: "test", SessionID: "item-session", Seq: seq, Event: event})
		if err != nil {
			t.Fatal(err)
		}
	}
	report(1, map[string]any{"type": "accepted", "run_id": runID, "input_id": "item-input", "text": input.Content})
	coordinator := sdk.New(f.e.ts.URL, input.Access.Token)
	coordinator.Source = &sdk.ConversationSource{ConversationID: input.ConversationID, AgentID: input.AgentID, SessionID: "item-session", RunID: runID}
	var foreign sdk.ItemDetail
	if status := f.e.req(f.token, "POST", "/api/items", sdk.CreateItemRequest{Title: "Independent", ConversationID: independent.Conversation.ID}, &foreign).StatusCode; status != 201 {
		t.Fatal(status)
	}
	if _, err := coordinator.GetItem(ctx, foreign.Item.ID); !sdk.IsStatus(err, 403) {
		t.Fatal(err)
	}
	detail, err := coordinator.GetConversationItem(ctx, root.Conversation.ID)
	if err != nil || detail.Item.ID != id {
		t.Fatal(detail, err)
	}
	if _, err := coordinator.PublishItemUpdate(ctx, id, "", sdk.ItemUpdateRequest{Summary: "Missing source"}); !sdk.IsStatus(err, 400) {
		t.Fatal(err)
	}
	if _, err := coordinator.PublishItemUpdate(ctx, id, "", sdk.ItemUpdateRequest{Summary: "Wrong source", MessageIDs: []string{other.Message.ID}}); !sdk.IsStatus(err, 404) {
		t.Fatal(err)
	}
	result, err := coordinator.PublishItemUpdate(ctx, id, "", update)
	if err != nil || result.PublishedBy != f.agent || len(result.Sources) != 1 || result.Sources[0].MessageID != root.Message.ID {
		t.Fatal(result, err)
	}
	if entry := inbox(updateToken, 1, 0)[sdk.ItemFollowUpdates]; !entry.Unread || entry.ConversationID != "" {
		t.Fatal(entry)
	}
	update.Summary = "Installation and restart verified"
	revised, err := coordinator.PublishItemUpdate(ctx, id, result.ID, update)
	if err != nil || revised.ID != result.ID || revised.PublishedAt != result.PublishedAt || revised.Summary != update.Summary {
		t.Fatal(revised, err)
	}
	page, err := human.ListItemUpdates(ctx, id, 0)
	if err != nil || len(page.Items) != 1 || page.Items[0].Summary != update.Summary || page.Items[0].Sources[0].Preview != "Confirm installation" {
		t.Fatal(page, err)
	}
	if _, err := coordinator.PublishItemUpdate(ctx, id, result.ID, update); err != nil {
		t.Fatal(err)
	}
	inbox(updateToken, 2, 0)
	visibleUpdates, err := sdk.New(f.e.ts.URL, updateToken).ListItemUpdates(ctx, id, 0)
	if err != nil || len(visibleUpdates.Items) != 1 || len(visibleUpdates.Items[0].Sources) != 1 {
		t.Fatal(visibleUpdates, err)
	}
	status(updateToken, "PUT", itemPath+"/inbox/read", sdk.ReadItemInboxRequest{Kind: sdk.ItemFollowUpdates, ActivitySeq: 1}, 204)
	if !inbox(updateToken, 2, 0)[sdk.ItemFollowUpdates].Unread {
		t.Fatal("reading an older revision cleared the new update")
	}
	report(2, map[string]any{"type": "result", "run_id": runID, "input_ids": []string{"item-input"}, "status": "completed", "output": "Done"})
	inbox(updateToken, 2, 0)
	rows := inbox(conversationToken, 2, 1)
	if !rows[sdk.ItemFollowUpdates].Unread || !rows[sdk.ItemFollowConversation].Unread ||
		rows[sdk.ItemFollowConversation].ConversationID != root.Conversation.ID {
		t.Fatal(rows)
	}
	status(conversationToken, "PUT", itemPath+"/inbox/read", sdk.ReadItemInboxRequest{Kind: sdk.ItemFollowConversation, ActivitySeq: 1}, 204)
	rows = inbox(conversationToken, 2, 1)
	if !rows[sdk.ItemFollowUpdates].Unread || rows[sdk.ItemFollowConversation].Unread {
		t.Fatal(rows)
	}
	setFollower(conversationToken, conversationFollower.ID, sdk.ItemFollowUpdates, 204)
	inbox(conversationToken, 2, 0)
	status(updateToken, "DELETE", itemPath+"/followers/"+updateFollower.ID, nil, 204)
	inbox(updateToken, 0, 0)
	status(updateToken, "GET", itemPath, nil, 200)

	if _, err = coordinator.PublishItemUpdate(ctx, id, result.ID, update); !sdk.IsStatus(err, 403) {
		t.Fatal(err)
	}
	detail, err = human.GetItem(ctx, id)
	if err != nil || detail.Body.Version != 1 {
		t.Fatal(detail, err)
	}
}

func TestItemOptionalBindingIsExclusive(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	createItem := func(title string) sdk.ItemDetail {
		t.Helper()
		var out sdk.ItemDetail
		if status := f.e.req(f.token, "POST", "/api/items", sdk.CreateItemRequest{Title: title}, &out).StatusCode; status != 201 || out.Item.ConversationID != "" {
			t.Fatal(status, out)
		}
		return out
	}
	one, two := createItem("Independent Item"), createItem("Other Item")
	createConversation := func(mode string) string {
		t.Helper()
		out, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Title: "Independent conversation", Mode: mode})
		if err != nil || out.Conversation.ItemID != 0 {
			t.Fatal(out, err)
		}
		return out.Conversation.ID
	}
	first, second := createConversation("single"), createConversation("collaborative")
	bind := func(item int64, conversation string) int {
		return f.e.code(f.token, "PUT", fmt.Sprintf("/api/items/%d/conversation", item), sdk.BindItemConversation{ConversationID: conversation})
	}

	// Two concurrent requests using different Item rows must still have a single winner.
	results := make(chan int, 2)
	go func() { results <- bind(one.Item.ID, first) }()
	go func() { results <- bind(two.Item.ID, first) }()
	a, b := <-results, <-results
	if !((a == 200 && b == 409) || (a == 409 && b == 200)) {
		t.Fatal(a, b)
	}
	winner, err := human.GetConversationItem(ctx, first)
	if err != nil || winner.Item.ConversationID != first {
		t.Fatal(winner, err)
	}
	if status := bind(winner.Item.ID, first); status != 200 {
		t.Fatal(status)
	}
	if status := bind(winner.Item.ID, second); status != 409 {
		t.Fatal(status)
	}
	other, err := human.GetConversation(ctx, "", second)
	if err != nil || other.Conversation.ItemID != 0 {
		t.Fatal(other, err)
	}
}
