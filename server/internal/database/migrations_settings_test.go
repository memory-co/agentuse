package database

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/security"
)

func TestSettingsMigrationPreservesServerSecurity(t *testing.T) {
	for _, copied := range []bool{false, true} {
		name := "old table"
		if copied {
			name = "previously copied"
		}
		t.Run(name, func(t *testing.T) {
			config := backendConfig(t)
			db, err := OpenConfig(config)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := migrateServerSecurity(db.db); err != nil {
				t.Fatal(err)
			}
			material, err := security.NewMaterial(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			key := security.RandomKey()
			record, err := material.Seal(key)
			if err != nil {
				t.Fatal(err)
			}
			old := legacyServerSecurity{ID: 1, Version: record.Version, ServerID: record.ServerID, Encrypted: record.Encrypted, Payload: record.Payload}
			if err := db.db.Create(&old).Error; err != nil {
				t.Fatal(err)
			}
			if !copied {
				if err := db.db.Migrator().DropTable(&models.Setting{}); err != nil {
					t.Fatal(err)
				}
			} else if err := copyServerSecuritySetting(db.db); err != nil {
				t.Fatal(err)
			}
			if err := db.db.Exec("DELETE FROM schema_migrations WHERE id=?", "0009_v4_settings").Error; err != nil {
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
			if upgraded.db.Migrator().HasTable(&legacyServerSecurity{}) {
				t.Fatal("legacy table remained after the migration")
			}
			var setting models.Setting
			if err := upgraded.db.Take(&setting, "setting_key=?", models.ServerSecuritySettingKey).Error; err != nil {
				t.Fatal(err)
			}
			var current security.Record
			if err := json.Unmarshal(setting.Value, &current); err != nil {
				t.Fatal(err)
			}
			if current.ServerID != old.ServerID || current.Encrypted != old.Encrypted || current.Version != old.Version || !bytes.Equal(current.Payload, old.Payload) {
				t.Fatal("migration changed the original security record")
			}
			if _, err := current.Open(key); err != nil {
				t.Fatal(err)
			}
		})
	}
}
