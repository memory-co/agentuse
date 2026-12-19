package database

import (
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestInitialSchema(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ids []string
	if err := db.db.Table("v2_schema_migrations").Order("id").Pluck("id", &ids).Error; err != nil || len(ids) != len(migrations()) || ids[0] != InitialMigration {
		t.Fatalf("expected migrations starting with the baseline, got %v: %v", ids, err)
	}
	m := db.db.Migrator()
	for _, retired := range []string{"v2_device_ports", "v2_device_port_events", "v2_device_capabilities", "v2_clients", "v2_devices", "v2_device_harnesses", "v2_import_clients", "v2_import_nodes", "v2_import_node_closure"} {
		if m.HasTable(retired) {
			t.Errorf("unexpected table %s", retired)
		}
	}
	for _, retired := range []string{"sn", "identity_hash", "credential_generation", "containers", "management", "runtime_revision"} {
		if m.HasColumn(&models.Node{}, retired) {
			t.Errorf("unexpected column %s", retired)
		}
	}
	tables, err := m.GetTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if !strings.HasPrefix(table, models.TablePrefix) && !strings.HasPrefix(table, "sqlite_") {
			t.Errorf("unexpected unversioned table %s", table)
		}
	}
	for _, model := range []any{&models.Item{}, &models.Agent{}, &models.Node{}, &models.NodePending{}, &models.Asset{}, &models.Page{}, &models.View{}} {
		if !m.HasColumn(model, "category") {
			t.Fatalf("missing category column for %T", model)
		}
	}
	if !m.HasTable("v2_items") || !m.HasTable("v2_routers") || m.HasColumn(&models.Namespace{}, "navigation") || m.HasColumn(&models.Namespace{}, "item_code") {
		t.Fatal("unexpected namespace schema")
	}
	for _, model := range DataModels() {
		stmt := &gorm.Statement{DB: db.db}
		if err := stmt.Parse(model); err != nil {
			t.Fatal(err)
		}
		if stmt.Schema.FieldsByDBName["workspace_id"] != nil {
			t.Errorf("legacy workspace column on %s", stmt.Schema.Table)
		}
	}
	for _, table := range []string{
		"v2_server_exports", "v2_settings", "v2_conversation_member", "v2_inbox", "v2_inbox_notification", "v2_item_relations", "v2_item_followers",
		"v2_item_tags", "v2_item_tag_assignments", "v2_harness_versions", "v2_resource_metadata",
		"v2_resource_permissions", "v2_page_publications", "v2_page_assets", "v2_metric_series", "v2_metric_samples",
	} {
		if !m.HasTable(table) {
			t.Errorf("missing table %s", table)
		}
	}
	for _, table := range []string{"server_security", "asset_references", "browser_sessions", "workspace_harnesses", "item_numbers"} {
		if m.HasTable(table) {
			t.Errorf("unexpected obsolete table %s", table)
		}
	}
	if !m.HasColumn(&models.ConversationAgentBinding{}, "CoordinationPlan") || m.HasColumn(&models.DeviceHarness{}, "enabled") {
		t.Fatal("fresh databases must include coordination plans and per-installation access")
	}
	for _, column := range []string{"conversation_id", "last_incoming_seq", "last_read_seq", "inbox_id", "recipient_type"} {
		if m.HasColumn(&models.Inbox{}, column) || m.HasColumn(&models.InboxNotification{}, column) {
			t.Errorf("unexpected inbox column %s", column)
		}
	}
	for _, column := range []string{"EventArchiveID", "EventMinSeq", "EventMaxSeq"} {
		if !m.HasColumn(&models.Run{}, column) {
			t.Errorf("missing run archive column %s", column)
		}
	}
	for _, idx := range []struct {
		model any
		name  string
	}{
		{&models.NodePort{}, "v2_node_ports_target"},
		{&models.DeviceHarness{}, "v2_node_harnesses_id"},
		{&models.Inbox{}, "v2_inbox_activity"},
		{&models.InboxNotification{}, "v2_inbox_notification_resource"},
		{&models.Page{}, "ConversationID"},
		{&models.Run{}, "v2_runs_agent_recent"},
		{&models.Run{}, "v2_runs_event_source"},
		{&models.Run{}, "v2_runs_archive_pending"},
		{&models.Harness{}, "v2_harness_name"},
		{&models.Harness{}, "v2_harness_namespace"},
		{&models.Asset{}, "v2_asset_code"},
	} {
		if !m.HasIndex(idx.model, idx.name) {
			t.Errorf("missing index %s on %T", idx.name, idx.model)
		}
	}
	for _, table := range []string{"v2_agents", "v2_nodes", "v2_node_pendings", "v2_asset", "v2_pages", "v2_node_ports", "v2_ingresses", "v2_operations"} {
		if !m.HasTable(table) || m.HasColumn(table, "visibility") {
			t.Errorf("unexpected schema for %s", table)
		}
	}
}

func TestInitialDefaults(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ws models.Namespace
	if err = db.db.Take(&ws, "id=?", "default").Error; err != nil || ws.Name != "Default" {
		t.Fatal(ws, err)
	}
	if err = db.db.Take(&models.TransactionLock{}, "id=?", 1).Error; err != nil {
		t.Fatal(err)
	}
	device := models.Node{ID: "device", Namespace: "default", Owner: "owner", Name: "not-a-hostname", CreatedAt: 1}
	if err = db.db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	var got models.Node
	if err = db.db.First(&got, "id=?", device.ID).Error; err != nil || got.Metrics != nil || got.Hostname != "" || got.LocalIP != "[]" || got.PublicIPv4 != "" || got.PublicIPv6 != "" {
		t.Fatal("network fields must start empty", err)
	}
}
