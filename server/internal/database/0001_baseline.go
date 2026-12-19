package database

import (
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Use a distinct ID so earlier databases cannot be mistaken for this baseline.
const InitialMigration = "0001_namespace_routes"

// createInitialSchema creates only v2 tables, under the migration lock.
func createInitialSchema(db *gorm.DB) error {
	schema := db.Session(&gorm.Session{NewDB: true})
	if db.Dialector.Name() == "mysql" {
		schema = schema.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	if err := schema.Migrator().CreateTable(append(DataModels(), &models.ServerExport{}, &models.TransactionLock{})...); err != nil {
		return err
	}

	for _, query := range []string{
		"CREATE INDEX v2_items_category ON v2_items (namespace,category)",
		"CREATE INDEX v2_agents_category ON v2_agents (namespace,category)",
		"CREATE INDEX v2_devices_category ON v2_devices (namespace,category)",
		"CREATE INDEX v2_asset_category ON v2_asset (namespace,category)",
		"CREATE INDEX v2_pages_category ON v2_pages (namespace,category)",
		"CREATE INDEX v2_views_category ON v2_views (namespace,category)",

		"CREATE INDEX v2_conversations_namespace_parent ON v2_conversations (namespace,parent_conversation_id,created_at,id)",
		"CREATE INDEX v2_messages_namespace_conversation ON v2_messages (namespace,conversation_id,seq)",
		"CREATE INDEX v2_items_namespace_active ON v2_items (namespace,deleted_at,item_id)",
		"CREATE INDEX v2_runs_namespace_conversation ON v2_runs (namespace,conversation_id,created_at,id)",
		"CREATE INDEX v2_runs_namespace_updated ON v2_runs (namespace,updated_at)",
		"CREATE INDEX v2_run_events_run_page ON v2_run_events (conversation_id,run_id,id)",
	} {
		if err := db.Exec(query).Error; err != nil {
			return err
		}
	}
	if err := db.Create(&models.Namespace{ID: workspace.DefaultID, Name: "Default", CreatedAt: time.Now().Unix()}).Error; err != nil {
		return err
	}
	return db.Create(&models.TransactionLock{ID: 1}).Error
}

// DataModels is the application table allowlist shared by the baseline and
// data export. Never enumerate unrelated tables in a shared database.
func DataModels() []any {
	return []any{
		&models.Namespace{}, &models.Router{}, &models.NamespaceMember{}, &models.User{},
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

		&models.Item{}, &models.ItemVersion{}, &models.ItemUpdate{}, &models.ItemUpdateMessage{},
		&models.ItemRelation{}, &models.ItemFollower{}, &models.ItemTag{}, &models.ItemTagAssignment{},
		&models.Node{}, &models.NodeClosure{}, &models.Ingress{},
	}
}
