package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestDecisionMigrationPreservesOpenRequests(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := db.db
	m := q.Migrator()
	parent, agent := "root", "coder"
	for _, row := range []any{
		&models.Conversation{ID: "child", ParentConversationID: &parent, ParentAgentID: &agent},
		&models.Run{ID: "run", ConversationID: "child", AgentID: agent, Status: "waiting"},
		&models.Inbox{WorkspaceID: "default", UserID: "member", ResourceType: "conversation", ResourceID: parent},
		&models.Decision{RequestID: "open", RunID: "run", ConversationID: "child", State: "pending", Payload: `{"kind":"permission"}`},
		&models.Decision{RequestID: "done", RunID: "run", ConversationID: "child", State: "replied", Payload: `{"answer":"deny"}`, UpdatedAt: 7},
	} {
		if err := q.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, idx := range []string{"decisions_conversation", "decisions_root_state", "decisions_run"} {
		if err := m.DropIndex(&models.Decision{}, idx); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		"ALTER TABLE decisions DROP COLUMN root_id",
		"ALTER TABLE decisions DROP COLUMN agent_id",
		"ALTER TABLE decisions DROP COLUMN answered_at",
		"ALTER TABLE decisions RENAME TO run_requests",
		"ALTER TABLE inbox DROP COLUMN decision_count",
		"DELETE FROM schema_migrations WHERE id='0003_decisions'",
	} {
		if err := q.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(q); err != nil {
		t.Fatal(err)
	}
	if m.HasTable("run_requests") {
		t.Fatal("obsolete table retained")
	}
	var history models.Decision
	if err := q.Take(&history, "request_id=?", "done").Error; err != nil || history.RootID != parent || history.AgentID != agent || history.AnsweredAt == nil || *history.AnsweredAt != 7 || history.AnsweredBy != nil {
		t.Fatal(history, err)
	}
	var summary models.Inbox
	if err := q.Take(&summary).Error; err != nil || summary.DecisionCount != 1 || summary.UnreadCount != 1 {
		t.Fatal(summary, err)
	}
	var notice models.InboxNotification
	if err := q.Take(&notice).Error; err != nil || notice.EventType != "decision" || notice.SourceID != "open" || notice.ResourceID != parent {
		t.Fatal(notice, err)
	}
}
