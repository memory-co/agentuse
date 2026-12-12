package controller

import (
	"context"
	"fmt"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestRecentAgentRuns(t *testing.T) {
	f := attachmentEnv(t, 1024, 4096)
	_, reader := f.e.user("reader", sdk.RoleUser)
	path := "/api/agents/" + f.agent
	ctx := context.Background()
	client := sdk.New(f.e.ts.URL, reader)
	if _, err := client.RecentAgentRuns(ctx, "", f.agent); !sdk.IsStatus(err, 404) {
		t.Fatal("private agent should not be listed", err)
	}
	if status := f.e.code(f.token, "PATCH", path+"/visibility", sdk.UpdateAgentVisibilityRequest{Visibility: sdk.AgentVisibilityWorkspace}); status != 204 {
		t.Fatal(status)
	}
	if rows, err := client.RecentAgentRuns(ctx, "", f.agent); err != nil || rows == nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if status := f.e.code(f.token, "PATCH", "/api/conversations/"+f.conversation.ID, map[string]string{"title": "Workspace thread"}); status != 200 {
		t.Fatal(status)
	}
	rows := []models.Run{}
	for i := 0; i < 13; i++ {
		rows = append(rows, models.Run{ID: fmt.Sprintf("run-%02d", i), ConversationID: f.conversation.ID, FirstMessageID: "first", AgentID: f.agent, AgentVersionID: fmt.Sprint(i), DeviceID: f.d.ID, Harness: "claude", CreatedAt: int64(i / 2), Status: "completed"})
	}
	rows[12].AgentID = "other-agent"
	if err := f.e.st.DB.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got, err := client.RecentAgentRuns(ctx, "", f.agent)
	if err != nil || len(got) != 10 {
		t.Fatal(got, err)
	}
	for i, r := range got {
		if r.ID != rows[11-i].ID || r.ConversationID != f.conversation.ID || r.ConversationTitle != "Workspace thread" || r.Status != "completed" || r.FirstMessageID != "first" || r.Harness != "claude" {
			t.Fatalf("row %d: %+v", i, r)
		}
	}
	if status := f.e.code(reader, "GET", "/api/conversations/"+f.conversation.ID+"?view=summary", nil); status != 200 {
		t.Fatal(status)
	}
	if status := f.e.code(reader, "POST", "/api/conversations/"+f.conversation.ID+"/runs/"+got[0].ID+"/cancel", map[string]any{}); status != 403 {
		t.Fatal(status)
	}
}
