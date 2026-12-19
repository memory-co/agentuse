package database

import (
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Use a distinct ID so earlier databases cannot be mistaken for this baseline.
const InitialMigration = "0001_namespace_node_ports"

// createInitialSchema creates only v2 tables, under the migration lock.
func createInitialSchema(db *gorm.DB) error {
	if err := createSchema(db, DataModels()); err != nil {
		return err
	}
	if err := db.Exec(inventorySQL).Error; err != nil {
		return err
	}
	return db.Exec(previewsSQL).Error
}
func createSchema(db *gorm.DB, list []any) error {
	schema := db.Session(&gorm.Session{NewDB: true})
	if db.Dialector.Name() == "mysql" {
		schema = schema.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	if err := schema.Migrator().CreateTable(append(list, &models.ServerExport{}, &models.TransactionLock{})...); err != nil {
		return err
	}

	for _, query := range []string{
		"CREATE INDEX v2_items_category ON v2_items (namespace,category)",
		"CREATE INDEX v2_agents_category ON v2_agents (namespace,category)",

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

		&models.NodePending{}, &models.DeviceHarness{}, &models.NodePort{},
		&models.Harness{}, &models.HarnessVersion{},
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
		&models.Provider{}, &models.Node{}, &models.NodeClosure{}, &models.Ingress{},
	}
}

// This read-only projection keeps existing dispatch handles distinct across
// namespaces. Only a node with a verified key can appear as registered.
const inventorySQL = `CREATE VIEW v2_client_inventory AS
 SELECT client_id AS id, namespace, owner AS user_id, name, category, id AS node_id,
 client_public_key_hash AS public_key_hash, client_status AS status, client_version,
 client_last_seen_at AS last_seen_at, created_at, id AS sn, hostname, local_ip, public_ipv4, public_ipv6, metrics, capabilities, TRUE AS target_locked
 FROM v2_nodes WHERE client_id IS NOT NULL AND client_public_key_hash IS NOT NULL
 UNION ALL
 SELECT client_id, namespace, owner, name, category, target_node_id,
 client_public_key_hash,'pending','',NULL,created_at,'','',NULL,'','',NULL,NULL,target_locked
 FROM v2_node_pendings`

// Only the proxy route pinned to this Client may be sent down its tunnel.
const previewsSQL = `CREATE VIEW v2_port_previews AS
 SELECT i.id, i.namespace, i.node_id, i.device_id, i.port_id AS target_id, p.port,
 i.display_name AS name, (i.desired_state='Open') AS enabled, i.ttl_minutes,
 COALESCE(i.expires_at,0) AS expires_at, i.conversation_id, i.parent_conversation_id,
 i.agent_id, i.parent_agent_id, i.created_at, i.updated_at
 FROM v2_ingresses i JOIN v2_node_ports p
 ON p.namespace=i.namespace AND p.node_id=i.node_id AND p.id=i.port_id
 WHERE i.type='agentuse-proxy' AND i.preview_id=i.id AND p.protocol='TCP'`
