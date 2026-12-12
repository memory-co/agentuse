package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestDevicePortMigration(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.db.Create(&models.Device{ID: "existing", UserID: "owner", CreatedAt: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Migrator().DropTable(&models.DevicePort{}); err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("DELETE FROM schema_migrations WHERE id='0022_v4_device_ports'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	var d models.Device
	if err := next.db.Take(&d, "id=?", "existing").Error; err != nil {
		t.Fatal("lost device", err)
	}
	if !next.db.Migrator().HasTable("device_ports") || !next.db.Migrator().HasIndex(&models.DevicePort{}, "device_ports_target") {
		t.Fatal("device port migration incomplete")
	}
}
