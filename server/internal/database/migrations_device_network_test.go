package database

import (
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestDeviceNetworkColumnsStartEmpty(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	device := models.Device{ID: "device", UserID: "owner", Name: "not-a-hostname", CreatedAt: 1}
	if err := db.db.Create(&device).Error; err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"Hostname", "LocalIP", "PublicIPv4", "PublicIPv6", "Metrics"} {
		if err := db.db.Migrator().DropColumn(&models.Device{}, field); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.db.Exec("DELETE FROM schema_migrations WHERE id IN ('0020_v4_device_network','0025_v4_device_metrics')").Error; err != nil {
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
	if err := upgraded.db.First(&got, "id=?", device.ID).Error; err != nil || !upgraded.db.Migrator().HasColumn(&models.Device{}, "Metrics") || got.Metrics != nil || got.Hostname != "" || got.LocalIP != "[]" || got.PublicIPv4 != "" || got.PublicIPv6 != "" {
		t.Fatal("network fields must start empty", err)
	}
}
