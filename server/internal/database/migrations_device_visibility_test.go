package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestDeviceVisibilityMigrationKeepsExistingDevicesPrivate(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	device := models.Device{ID: "existing-device", UserID: "owner", Name: "Existing", CreatedAt: 1}
	if err := db.db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("ALTER TABLE devices DROP COLUMN visibility").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.db.Exec("DELETE FROM schema_migrations WHERE id='0008_v4_device_visibility'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var got models.Device
	if err := upgraded.db.First(&got, "id=?", device.ID).Error; err != nil || got.Visibility != "private" || got.UserID != device.UserID {
		t.Fatal("existing device was not kept private", got, err)
	}
}
