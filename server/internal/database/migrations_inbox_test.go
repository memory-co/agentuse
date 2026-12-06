package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestConversationInboxMigrationBackfillsRootOwners(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	parentID, agentID := "root", "agent"
	if err := db.db.Create(&[]models.Conversation{
		{ID: parentID, WorkspaceID: "default", UserID: "owner", CreatedBy: "owner", Mode: "collaborative", CreatedAt: 10, UpdatedAt: 15},
		{ID: "child", WorkspaceID: "default", UserID: "owner", CreatedBy: "owner", Mode: "single", ParentConversationID: &parentID, ParentAgentID: &agentID},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Migrator().DropTable(&models.Inbox{}, &models.ConversationMember{}); err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("DELETE FROM schema_migrations WHERE id='0005_v4_conversation_members_inbox'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var members []models.ConversationMember
	if err := db.db.Find(&members).Error; err != nil || len(members) != 1 || members[0].ConversationID != parentID || members[0].UserID != "owner" || members[0].Role != "owner" {
		t.Fatal("backfilled members", members, err)
	}
	var inbox []models.Inbox
	if err := db.db.Find(&inbox).Error; err != nil || len(inbox) != 1 || inbox[0].ConversationID != parentID || inbox[0].UserID != "owner" || inbox[0].LastActivityAt != 15000 || inbox[0].LastIncomingSeq != inbox[0].LastReadSeq {
		t.Fatal("backfilled inbox", inbox, err)
	}
}
