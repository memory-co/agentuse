package database

import (
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Use a distinct ID so earlier databases cannot be mistaken for this baseline.
const InitialMigration = "0001_resource_inbox"

// createInitialSchema runs only on an empty database, under the migration lock.
func createInitialSchema(db *gorm.DB) error {
	schema := db.Session(&gorm.Session{NewDB: true})
	if db.Dialector.Name() == "mysql" {
		schema = schema.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	if err := schema.Migrator().CreateTable(append(DataModels(), &models.TransactionLock{})...); err != nil {
		return err
	}

	for _, query := range []string{
		"CREATE INDEX conversations_workspace_parent ON conversations (workspace_id,parent_conversation_id,created_at,id)",
		"CREATE INDEX messages_workspace_conversation ON messages (workspace_id,conversation_id,seq)",
		"CREATE INDEX issues_workspace_active ON issues (workspace_id,deleted_at,issue_id)",
		"CREATE INDEX runs_workspace_conversation ON runs (workspace_id,conversation_id,created_at,id)",
		"CREATE INDEX runs_workspace_updated ON runs (workspace_id,updated_at)",
		"CREATE INDEX run_events_run_page ON run_events (conversation_id,run_id,id)",
	} {
		if err := db.Exec(query).Error; err != nil {
			return err
		}
	}
	if err := db.Create(&models.Workspace{ID: workspace.DefaultID, Name: "Default", CreatedAt: time.Now().Unix()}).Error; err != nil {
		return err
	}
	return db.Create(&models.TransactionLock{ID: 1}).Error
}

// DataModels is the application table allowlist shared by the baseline and
// data export. Never enumerate unrelated tables in a shared database.
func DataModels() []any {
	return append([]any{
		&models.Workspace{}, &models.WorkspaceMember{}, &models.User{},
		&models.Operation{}, &models.Setting{}, &models.ServerUpgrade{},
		&models.ResourceMetadata{}, &models.ResourcePermission{}, &models.View{},

		&models.Device{}, &models.DeviceHarness{}, &models.DeviceCapability{}, &models.DeviceCertificate{},
		&models.DevicePort{}, &models.DevicePortEvent{}, &models.Harness{}, &models.HarnessVersion{},
		&models.Agent{}, &models.AgentVersion{}, &models.AgentAsset{},

		&models.Conversation{}, &models.ConversationVoiceCall{}, &models.ConversationMember{}, &models.ConversationAgentBinding{},
		&models.ConversationRound{}, &models.ConversationRunDelegation{}, &models.Message{},
		&models.Inbox{}, &models.InboxNotification{},
		&models.Run{}, &models.RunInput{}, &models.RunEvent{}, &models.Decision{}, &models.RunControl{},

		&models.File{}, &models.FileUse{}, &models.RunFileOutput{}, &models.Asset{},
		&models.Page{}, &models.PageAsset{}, &models.PagePublication{},
		&models.MetricSeries{}, &models.MetricSample{},

		&models.Issue{}, &models.IssueVersion{}, &models.IssueUpdate{}, &models.IssueUpdateMessage{},
		&models.ItemRelation{}, &models.ItemFollower{}, &models.ItemTag{}, &models.ItemTagAssignment{},
	}, nodeModels()...)
}
