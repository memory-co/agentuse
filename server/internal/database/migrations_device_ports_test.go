package database

import (
	"testing"
	"time"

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

func TestPortMigrationBoundsExistingPreviews(t *testing.T) {
	config := backendConfig(t)
	db, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.db.Migrator().DropTable(&models.DevicePortEvent{}, &models.DevicePort{}); err != nil {
		t.Fatal(err)
	}
	// Recreate the pre-TTL schema with one live and one disabled mapping.
	for _, query := range []string{
		"CREATE TABLE device_ports (id varchar(32) PRIMARY KEY, workspace_id varchar(128) NOT NULL, device_id varchar(128) NOT NULL,port integer NOT NULL, name varchar(128) NOT NULL, enabled boolean NOT NULL, visibility varchar(16) NOT NULL DEFAULT 'private', created_at bigint NOT NULL, updated_at bigint NOT NULL)",
		"INSERT INTO device_ports VALUES ('a','default','dev',3000,'app',true,'private',1,1),('b','default','dev',3001,'api',false,'private',1,1)",
		"DELETE FROM schema_migrations WHERE id='0024_v4_port_history_ttl'",
	} {
		if err := db.db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Unix()
	next, err := OpenConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	var ports []models.DevicePort
	if err := next.db.Order("id").Find(&ports).Error; err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].TTLMinutes != 60 || ports[0].ExpiresAt < start+3600 || ports[0].ExpiresAt > time.Now().Unix()+3600 || ports[1].TTLMinutes != 60 || ports[1].ExpiresAt != 0 || !next.db.Migrator().HasTable(&models.DevicePortEvent{}) {
		t.Fatal(ports)
	}
}
