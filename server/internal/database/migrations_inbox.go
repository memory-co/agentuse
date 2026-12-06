package database

import (
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

func migrateConversationMembers(db *gorm.DB) error {
	for _, model := range []any{&models.ConversationMember{}, &models.Inbox{}} {
		query := db.Session(&gorm.Session{NewDB: true})
		if query.Migrator().HasTable(model) {
			continue
		}
		if db.Dialector.Name() == "mysql" {
			query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		if err := query.Migrator().CreateTable(model); err != nil {
			return err
		}
	}
	if err := db.Exec(`INSERT INTO conversation_member (workspace_id,conversation_id,user_id,role,joined_at)
		SELECT c.workspace_id,c.id,c.user_id,'owner',c.created_at FROM conversations c
		WHERE c.parent_conversation_id IS NULL AND NOT EXISTS (
			SELECT 1 FROM conversation_member m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.user_id=c.user_id
		)`).Error; err != nil {
		return err
	}
	return db.Exec(`INSERT INTO inbox (workspace_id,conversation_id,user_id,last_activity_at,last_incoming_seq,last_read_seq)
		SELECT c.workspace_id,c.id,c.user_id,c.updated_at*1000,0,0 FROM conversations c
		WHERE c.parent_conversation_id IS NULL AND NOT EXISTS (
			SELECT 1 FROM inbox i WHERE i.workspace_id=c.workspace_id AND i.conversation_id=c.id AND i.user_id=c.user_id
		)`).Error
}
