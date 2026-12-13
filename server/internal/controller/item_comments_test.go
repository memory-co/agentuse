package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestItemCommentsAndCollaborativeReply(t *testing.T) {
	e := newEnv(t, Config{})
	ctx := context.Background()
	owner, ownerToken := e.user("activity-owner", sdk.RoleAdmin)
	member, memberToken := e.user("activity-member", sdk.RoleUser)
	admin, reader := sdk.New(e.ts.URL, ownerToken), sdk.New(e.ts.URL, memberToken)
	device := e.deviceWith(owner, "codex")
	runtime := sdk.AgentRuntime{DeviceID: device.ID, Harness: "codex"}
	agent, err := admin.CreateAgent(ctx, "", sdk.CreateAgentRequest{ID: "comment-bot", Access: namespaceUse(),
		AgentConfig: sdk.AgentConfig{Name: "Comment bot", Manager: runtime, Executors: []sdk.AgentRuntime{runtime}}})
	if err != nil {
		t.Fatal(err)
	}
	item, err := admin.CreateIssue(ctx, sdk.CreateIssueRequest{Title: "Workspace activity"})
	if err != nil {
		t.Fatal(err)
	}
	id := item.Issue.ID
	plain, err := reader.CreateItemComment(ctx, id, sdk.CreateItemCommentRequest{Body: "An ordinary comment"})
	if err != nil || plain.Kind != "comment" || plain.Summary != "An ordinary comment" || plain.AuthorName != member.Name || plain.ConversationMessageID != "" {
		t.Fatal(plain, err)
	}
	req := sdk.CreateItemCommentRequest{ID: uuid.NewString(), Body: "@comment-bot Please handle this", ToAgentIDs: []string{agent.ID}}
	if _, err := reader.CreateItemComment(ctx, id, req); !sdk.IsStatus(err, http.StatusBadRequest) {
		t.Fatal("agent call without a bound conversation", err)
	}
	if _, err := reader.EditIssueBody(ctx, id, sdk.IssueBodyRequest{BaseVersion: 1, Body: "unauthorized"}); !sdk.IsStatus(err, http.StatusForbidden) {
		t.Fatal("ordinary comment access changed administrative writes", err)
	}
	bound, err := admin.BindIssue(ctx, id, sdk.BindIssueConversation{CreateConversation: true})
	if err != nil {
		t.Fatal(err)
	}
	parent := bound.Issue.ConversationID
	comment, err := reader.CreateItemComment(ctx, id, req)
	if err != nil || comment.Summary != req.Body || comment.ConversationMessageID == "" || len(comment.Replies) != 1 || comment.Replies[0].Status != "pending" {
		t.Fatal(comment, err)
	}
	retried, err := reader.CreateItemComment(ctx, id, req)
	if err != nil || retried.ConversationMessageID != comment.ConversationMessageID {
		t.Fatal(retried, err)
	}
	collision := req
	collision.Body = "@comment-bot A different comment"
	if _, err := reader.CreateItemComment(ctx, id, collision); !sdk.IsStatus(err, http.StatusConflict) {
		t.Fatal("reused comment ID with changed text", err)
	}
	if _, err := reader.SendMessage(ctx, "", parent, sdk.MessageRequest{Prompt: "Direct conversation message"}); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("workspace read access changed direct conversation writes", err)
	}
	thread, err := reader.GetConversation(ctx, "", parent)
	if err != nil || len(thread.Messages) != 1 || thread.Messages[0].Content != req.Body || thread.Messages[0].AuthorUserID != member.ID {
		t.Fatal(thread, err)
	}
	other, err := admin.CreateWorkspace(ctx, sdk.CreateWorkspaceRequest{Name: "Different workspace"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.WithWorkspace(other.ID).ListIssueUpdates(ctx, id, 0); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("cross-workspace activity read", err)
	}
	if _, err := admin.WithWorkspace(other.ID).GetConversation(ctx, "", parent); !sdk.IsStatus(err, http.StatusNotFound) {
		t.Fatal("cross-workspace conversation read", err)
	}

	accept := func(expectedConversation string) (*sdk.Client, func(string)) {
		t.Helper()
		input, err := e.st.RunService.DispatchMessage(ctx, device)
		if err != nil || input.ConversationID != expectedConversation || input.Access == nil {
			t.Fatal(input, err)
		}
		if strings.Contains(input.Context, "appear automatically below that comment") != (expectedConversation == parent) {
			t.Fatal("unexpected comment delivery instructions", input.Context)
		}
		runID, sessionID := uuid.NewString(), uuid.NewString()
		seq := int64(1)
		if input.ResumeSessionID != "" {
			sessionID = input.ResumeSessionID
			seq = 3
		}
		report := func(seq int64, event map[string]any) {
			raw, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			if err := e.st.ConversationService.ReportClientEvent(ctx, device.ID, protocol.ClientEvent{
				AccessToken: input.Access.Token, ConversationID: input.ConversationID, MessageID: input.MessageID,
				AgentID: input.AgentID, AgentVersionID: input.AgentVersionID, SessionID: sessionID, Seq: seq, Event: raw,
			}); err != nil {
				t.Fatal(err)
			}
		}
		report(seq, map[string]any{"type": "accepted", "run_id": runID, "input_id": runID, "text": input.Content})
		client := sdk.New(e.ts.URL, input.Access.Token)
		return client, func(text string) {
			result := map[string]any{"type": "result", "run_id": runID, "input_ids": []string{runID}, "status": "completed", "output": text}
			if text == "ask" {
				result["output"] = ""
				result["deferred_questions"] = []any{map[string]any{"type": "request", "kind": "question", "state": "pending", "request_id": "review", "run_id": runID, "questions": []any{map[string]string{"id": "approve", "text": "Which language?"}}}}
			}
			report(seq+1, result)
		}
	}
	reply := func() sdk.ItemCommentReply {
		t.Helper()
		activity, err := reader.ListIssueUpdates(ctx, id, 0)
		if err != nil || len(activity.Items) != 2 || len(activity.Items[0].Replies) != 1 {
			t.Fatal(activity, err)
		}
		return activity.Items[0].Replies[0]
	}

	manager, done := accept(parent)
	child, err := manager.CreateConversation(ctx, "", sdk.CreateConversationRequest{ParentConversationID: parent, Executor: 1, Prompt: "Do the work"})
	if err != nil {
		t.Fatal(err)
	}
	done("I delegated the work.")
	if out := reply(); out.Status != "running" || out.Body != "" {
		t.Fatal("intermediate handoff appeared as a final reply", out)
	}
	if _, err := reader.GetConversation(ctx, "", child.Conversation.ID); err != nil {
		t.Fatal("a member cannot read a linked child conversation", err)
	}
	_, finishChild := accept(child.Conversation.ID)
	finishChild("Worker result")
	if out := reply(); out.Status != "running" || out.Body != "" {
		t.Fatal("unreviewed child result appeared in the activity", out)
	}
	_, finishReview := accept(parent)
	finishReview("ask")
	if out := reply(); out.Status != "waiting" || out.Body != "" {
		t.Fatal(out)
	}
	summary, err := admin.GetConversation(ctx, "", parent)
	if err != nil || len(summary.Questions) != 1 {
		t.Fatal(summary, err)
	}
	if err := admin.ReplyRunRequest(ctx, "", parent, summary.Questions[0].RunID, "review", map[string]string{"approve": "Go"}); err != nil {
		t.Fatal(err)
	}
	if out := reply(); out.Status != "running" || out.Body != "" {
		t.Fatal(out)
	}
	_, finishResume := accept(parent)
	finishResume("Final reviewed answer")
	out := reply()
	if out.Status != "completed" || out.Body != "Final reviewed answer" || out.MessageID == "" || out.AgentID != agent.ID {
		t.Fatal(out)
	}
	thread, err = reader.GetConversation(ctx, "", parent)
	if err != nil || thread.Messages[len(thread.Messages)-1].ID != out.MessageID {
		t.Fatal("the activity did not reference the original conversation response", thread, err)
	}
}
