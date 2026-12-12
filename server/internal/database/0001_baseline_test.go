package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestInitialSchema(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ids []string
	if err := db.db.Table("schema_migrations").Order("id").Pluck("id", &ids).Error; err != nil || len(ids) != len(migrations()) || ids[0] != InitialMigration {
		t.Fatalf("expected migrations starting with the baseline, got %v: %v", ids, err)
	}
	m := db.db.Migrator()
	for _, table := range []string{
		"settings", "conversation_member", "inbox", "item_relations", "item_followers",
		"item_tags", "item_tag_assignments", "harness_versions", "resource_metadata",
		"resource_permissions", "page_publications", "page_assets", "metric_series", "metric_samples",
	} {
		if !m.HasTable(table) {
			t.Errorf("missing table %s", table)
		}
	}
	for _, table := range []string{"server_security", "asset_references", "browser_sessions", "workspace_harnesses", "issue_numbers"} {
		if m.HasTable(table) {
			t.Errorf("unexpected obsolete table %s", table)
		}
	}
	for _, idx := range []struct {
		model any
		name  string
	}{
		{&models.DevicePort{}, "device_ports_target"},
		{&models.Page{}, "ConversationID"},
		{&models.Run{}, "runs_agent_recent"},
		{&models.Harness{}, "harness_name"},
		{&models.Harness{}, "harness_workspace"},
		{&models.Asset{}, "asset_code"},
	} {
		if !m.HasIndex(idx.model, idx.name) {
			t.Errorf("missing index %s on %T", idx.name, idx.model)
		}
	}
	for _, table := range []string{"agents", "devices", "asset", "pages", "device_ports", "device_port_events"} {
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
	var ws models.Workspace
	if err = db.db.Take(&ws, "id=?", "default").Error; err != nil || ws.Name != "Default" || ws.ItemCode != "issue" || ws.ItemIcon != "list-checks" {
		t.Fatal(ws, err)
	}
	if err = db.db.Take(&models.TransactionLock{}, "id=?", 1).Error; err != nil {
		t.Fatal(err)
	}
	device := models.Device{ID: "device", UserID: "owner", Name: "not-a-hostname", CreatedAt: 1}
	if err = db.db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	var got models.Device
	if err = db.db.First(&got, "id=?", device.ID).Error; err != nil || got.Metrics != nil || got.Hostname != "" || got.LocalIP != "[]" || got.PublicIPv4 != "" || got.PublicIPv6 != "" {
		t.Fatal("network fields must start empty", err)
	}
}
