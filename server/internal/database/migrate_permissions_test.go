package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestMigrateResourcePermissions(t *testing.T) {
	db, err := OpenConfig(backendConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := db.db.Migrator()
	if !m.HasTable(&models.ResourcePermission{}) {
		t.Fatal("missing resource_permissions")
	}
	for _, table := range []string{"agents", "devices", "asset", "pages", "device_ports", "device_port_events"} {
		if !m.HasTable(table) || m.HasColumn(table, "visibility") {
			t.Errorf("unexpected schema for %s", table)
		}
	}
}
