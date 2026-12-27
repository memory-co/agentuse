package database

import (
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func migrateChannels(tx *gorm.DB) error {
	m := tx.Migrator()
	if !m.HasTable(&models.Channel{}) {
		schema := tx.Session(&gorm.Session{NewDB: true})
		if tx.Dialector.Name() == "mysql" {
			schema = schema.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		if err := schema.Migrator().CreateTable(&models.Channel{}); err != nil {
			return err
		}
	}
	for _, change := range []struct {
		model  any
		fields []string
		index  string
	}{
		{&models.Conversation{}, []string{"ChannelID", "ExternalChatID", "ExternalChatType", "ExternalChatName"}, "v2_conversations_chat"},
		{&models.Message{}, []string{"ExternalMessageID", "ExternalSenderID", "ExternalSenderName", "ExternalCreatedAt"}, "v2_messages_external"},
	} {
		// Fresh installations already have the new constraints and indexes.
		if m.HasIndex(change.model, change.index) {
			continue
		}
		for _, field := range change.fields {
			if !m.HasColumn(change.model, field) {
				if err := m.AddColumn(change.model, field); err != nil {
					return err
				}
			}
		}
		if _, messages := change.model.(*models.Message); messages {
			if err := allowExternalAuthors(tx); err != nil {
				return err
			}
		}
		if err := m.CreateIndex(change.model, change.index); err != nil {
			return err
		}
	}
	return nil
}

func allowExternalAuthors(tx *gorm.DB) error {
	m := tx.Migrator()
	sqlite := tx.Dialector.Name() == "sqlite"
	// The SQLite driver rebuilds the table when replacing a CHECK. Preserve
	// both the ORM indexes and the composite index from the baseline.
	var indexes []string
	if sqlite {
		if err := tx.Raw("SELECT sql FROM sqlite_master WHERE type='index' AND tbl_name='v2_messages' AND sql IS NOT NULL").Scan(&indexes).Error; err != nil {
			return err
		}
	}
	for _, check := range []string{"v2_messages_role", "v2_messages_author_identity"} {
		if !sqlite && m.HasConstraint(&models.Message{}, check) {
			if err := m.DropConstraint(&models.Message{}, check); err != nil {
				return err
			}
		}
		if err := m.CreateConstraint(&models.Message{}, check); err != nil {
			return err
		}
	}
	for _, sql := range indexes {
		if err := tx.Exec(sql).Error; err != nil {
			return err
		}
	}
	return nil
}
