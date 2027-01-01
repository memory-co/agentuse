package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestItemBindingSearch(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	client := sdk.New(f.e.ts.URL, f.token)
	create := func(title, conversation string) sdk.Item {
		t.Helper()
		out, err := client.CreateItem(ctx, sdk.CreateItemRequest{Title: title, ConversationID: conversation})
		if err != nil {
			t.Fatal(err)
		}
		return out.Item
	}
	a := create("Fix 50%_移动端", "")
	b := create("Fix 500 移动端", f.conversation.ID)
	archived := create("Fix 50%_移动端", "")
	if got := f.e.code(f.token, "DELETE", fmt.Sprintf("/api/items/%d", archived.ID), nil); got != 204 {
		t.Fatal(got)
	}
	for i := 0; i < 21; i++ {
		create(fmt.Sprintf("Other %d", i), "")
	}
	list := func(text string, cursor int64) sdk.ItemPage {
		t.Helper()
		var page sdk.ItemPage
		path := fmt.Sprintf("/api/items?unbound=true&created_by=%s&search=%s&before=%d", f.u.ID, url.QueryEscape(text), cursor)
		if got := f.e.req(f.token, "GET", path, nil, &page).StatusCode; got != 200 {
			t.Fatal(got)
		}
		for _, item := range page.Items {
			if item.ConversationID != "" || item.ID == b.ID || item.ID == archived.ID {
				t.Fatal("unexpected binding candidate", item)
			}
		}
		return page
	}
	for _, search := range []string{"fIx", "移动端", "%_", fmt.Sprint(a.ID), fmt.Sprintf("#%d", a.ID)} {
		if page := list(search, 0); len(page.Items) != 1 || page.Items[0].ID != a.ID {
			t.Fatalf("search %q: %+v", search, page)
		}
	}
	if page := list(fmt.Sprint(b.ID), 0); len(page.Items) != 0 {
		t.Fatal("bound match by number", page)
	}
	first := list("", 0)
	if len(first.Items) != 20 || first.NextCursor == 0 || len(list("", first.NextCursor).Items) != 2 {
		t.Fatal("pagination", first)
	}
	if got := f.e.code(f.token, "GET", "/api/items?unbound=nope", nil); got != 400 {
		t.Fatal(got)
	}
}

func TestItemCreationFromRun(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		request bool
	}{{"single", false}, {"single", true}, {"collaborative", true}} {
		t.Run(fmt.Sprintf("%s/request=%t", tc.mode, tc.request), func(t *testing.T) {
			f := attachmentEnv(t, 4096, 16384)
			ctx := context.Background()
			human := sdk.New(f.e.ts.URL, f.token)
			thread, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: tc.mode, Prompt: "Review a change"})
			if err != nil {
				t.Fatal(err)
			}
			id := thread.Conversation.ID
			request := sdk.MessageRequest{Prompt: "Summarize and link the discussion", CreateItem: true}
			if _, err := human.SendMessage(ctx, "", id, request); !sdk.IsStatus(err, 400) {
				t.Fatal("missing recipient", err)
			}
			request.ToAgentIDs = []string{f.agent}
			request.CreateItem = tc.request
			reply, err := human.SendMessage(ctx, "", id, request)
			if err != nil {
				t.Fatal(err)
			}
			p, err := f.e.st.RunService.DispatchMessage(ctx, f.d)
			if err != nil || p.MessageID != reply.Message.ID || strings.Contains(p.Context, "agentuse harness context item create") != tc.request || strings.Contains(p.Context, "agentuse harness context conversation create") {
				t.Fatal("unexpected delivery", p.Context, err)
			}
			agent := sdk.New(f.e.ts.URL, p.Access.Token)
			create := sdk.CreateItemRequest{ConversationID: id, Title: "Review result", Body: "Confirmed requirements and remaining work."}
			if _, err = agent.CreateItem(ctx, create); !sdk.IsStatus(err, 403) {
				t.Fatal("preparation allowed", err)
			}
			runID := uuid.NewString()
			report := func(seq int64, event map[string]any) {
				t.Helper()
				raw, _ := json.Marshal(event)
				if err := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{
					AccessToken: p.Access.Token, ConversationID: id, MessageID: p.MessageID, AgentID: p.AgentID, AgentVersionID: p.AgentVersionID, Revision: "test", SessionID: "test-item", Seq: seq, Event: raw,
				}); err != nil {
					t.Fatal(err)
				}
			}
			report(1, map[string]any{"type": "accepted", "run_id": runID, "input_id": "item-input", "text": p.Content})
			agent.Source = &sdk.ConversationSource{ConversationID: id, AgentID: p.AgentID, SessionID: "test-item", RunID: runID}
			if !tc.request {
				if _, err = agent.CreateItem(ctx, create); !sdk.IsStatus(err, 403) {
					t.Fatal("unrequested creation", err)
				}
				return
			}
			if _, err = agent.SendMessage(ctx, "", id, request); !sdk.IsStatus(err, 403) {
				t.Fatal("agent may not grant itself access", err)
			}
			for _, other := range []string{"", f.conversation.ID} {
				wrong := create
				wrong.ConversationID = other
				if _, err = agent.CreateItem(ctx, wrong); !sdk.IsStatus(err, 403) {
					t.Fatal("outside conversation", other, err)
				}
			}
			item, err := agent.CreateItem(ctx, create)
			if err != nil || item.Item.ConversationID != id || item.Item.Owner != f.u.ID || item.Body.AuthorAgentID != p.AgentID || item.Body.Body != create.Body {
				t.Fatal(item, err)
			}
			if _, err = agent.CreateItem(ctx, create); !sdk.IsStatus(err, 409) {
				t.Fatal("duplicate creation", err)
			}
			if _, err = human.SendMessage(ctx, "", id, request); !sdk.IsStatus(err, 409) {
				t.Fatal("already linked", err)
			}
			report(2, map[string]any{"type": "result", "run_id": runID, "input_ids": []string{"item-input"}, "status": "completed", "output": "Linked"})
			if _, err = agent.CreateItem(ctx, create); !sdk.IsStatus(err, 403) {
				t.Fatal("completed run", err)
			}
			got, err := human.GetConversationItem(ctx, id)
			if err != nil || got.Item.ID != item.Item.ID || got.Item.Title != create.Title {
				t.Fatal(got, err)
			}
		})
	}
}
