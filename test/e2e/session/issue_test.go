package session

import (
	"context"
	"testing"
	"time"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

func TestCoordinatorCreatesItemAndRevisesUpdate(t *testing.T) {
	e2eutil.Skip(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	srv := e2eutil.StartServer(t, e2eutil.Binary(t, "agentuse-server"), t.TempDir())
	c := sdk.New(srv.URL, srv.AdminToken)
	// Changing the workspace label and code must not change the context CLI.
	if _, err := c.UpdateItemDefinition(ctx, "default", sdk.UpdateItemDefinitionRequest{ItemName: "需求", ItemCode: "requirement"}); err != nil {
		t.Fatal(err)
	}
	user := "issue-owner"
	owner, err := c.CreateUser(ctx, sdk.CreateUserRequest{ID: user, Name: "Issue owner", Email: "issue-owner@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	ownerClient := sdk.New(srv.URL, owner.Token)
	device := runDaemonForMulti(t, c, user, t.TempDir(), e2eutil.Binary(t, "agentuse"), e2eutil.Binary(t, "fakeharness"), true)
	agent, err := c.CreateAgent(ctx, user, sdk.CreateAgentRequest{ID: "issue-coordinator", AgentConfig: sdk.AgentConfig{Name: "Coordinator", Manager: sdk.AgentRuntime{DeviceID: device.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: device.ID, Harness: "claude"}}}})
	if err != nil {
		t.Fatal(err)
	}
	root, err := c.CreateConversation(ctx, user, sdk.CreateConversationRequest{Mode: "collaborative", Prompt: "Review mobile scrolling"})
	if err != nil || root.Conversation.IssueID != 0 {
		t.Fatal(root, err)
	}
	wait := func(message, output string) {
		t.Helper()
		detail, err := c.WaitMessageRuns(ctx, user, root.Conversation.ID, message, 50*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range detail.Runs {
			if run.FirstMessageID == message && run.Status == "completed" && run.Output == output {
				return
			}
		}
		t.Fatalf("missing completed coordinator result for %s", message)
	}
	create, err := ownerClient.SendMessage(ctx, "", root.Conversation.ID, sdk.MessageRequest{Prompt: "item:create", CreateItem: true, ToAgentIDs: []string{agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	wait(create.Message.ID, "Item linked")
	item, err := ownerClient.GetConversationIssue(ctx, root.Conversation.ID)
	if err != nil || item.Issue.Owner != user || item.Issue.Title != "Mobile scrolling" || item.Body.AuthorAgentID != agent.ID || item.Body.Body != "Verify the mobile scroll position." {
		t.Fatal(item, err)
	}
	id := item.Issue.ID
	publish, err := c.SendMessage(ctx, user, root.Conversation.ID, sdk.MessageRequest{Prompt: "item:publish", ToAgentIDs: []string{agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	wait(publish.Message.ID, "Item Update published")
	first, err := c.ListIssueUpdates(ctx, id, 0)
	if err != nil || len(first.Items) != 1 || first.Items[0].Summary != "Initial verification" {
		t.Fatal(first, err)
	}
	request, err := c.SendMessage(ctx, user, root.Conversation.ID, sdk.MessageRequest{Prompt: "item:revise", ToAgentIDs: []string{agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	wait(request.Message.ID, "Item Update revised")
	updated, err := c.ListIssueUpdates(ctx, id, 0)
	if err != nil || len(updated.Items) != 1 || updated.Items[0].ID != first.Items[0].ID ||
		updated.Items[0].Summary != "Updated verification" || len(updated.Items[0].Sources) != 1 || updated.Items[0].Sources[0].MessageID != request.Message.ID {
		t.Fatal(updated, err)
	}
	detail, err := c.GetIssue(ctx, id)
	if err != nil || detail.Body.Version != 2 || detail.Body.Body != "Confirmed acceptance" {
		t.Fatal(detail, err)
	}
}
