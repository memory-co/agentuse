package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestDeviceHarnessAccessMigration(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &models.DeviceHarness{}
	m := db.db.Migrator()
	if !m.HasIndex(h, "device_harnesses_id") || m.HasColumn(h, "enabled") {
		t.Fatal("unexpected initial harness schema")
	}
	if err = m.DropIndex(h, "device_harnesses_id"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"ALTER TABLE device_harnesses DROP COLUMN id",
		"ALTER TABLE device_harnesses ADD COLUMN enabled SMALLINT NOT NULL DEFAULT 0",
		"INSERT INTO device_harnesses(device_id,user_id,harness,enabled,available,updated_at) VALUES ('d','u','codex',1,1,12), ('d','u','claude',0,0,13)",
		"DELETE FROM schema_migrations WHERE id='0003_device_harness_access'",
	} {
		if err = db.db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var got []models.DeviceHarness
	m = upgraded.db.Migrator()
	if err = upgraded.db.Order("updated_at").Find(&got).Error; err != nil || len(got) != 2 ||
		got[0].ID == "" || got[1].ID == "" || got[0].ID == got[1].ID || got[0].Available != 1 || got[1].Available != 0 ||
		m.HasColumn(h, "enabled") || !m.HasIndex(h, "device_harnesses_id") || !m.HasIndex(h, "device_harnesses_user_harness") {
		t.Fatal(got, err)
	}
	var count int64
	if err = upgraded.db.Model(&models.ResourcePermission{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("legacy switches must not create grants", count, err)
	}
}
