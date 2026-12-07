package database

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/security"
	"gorm.io/gorm"
)

// legacyServerSecurity preserves the schema for migration 0007.
type legacyServerSecurity struct {
	ID        int    `gorm:"primaryKey;autoIncrement:false;check:server_security_singleton,id=1"`
	Version   int    `gorm:"not null"`
	ServerID  string `gorm:"size:64;not null"`
	Encrypted bool   `gorm:"not null"`
	Payload   []byte `gorm:"not null"`
}

func (legacyServerSecurity) TableName() string { return "server_security" }

func migrateServerSecurity(db *gorm.DB) error {
	if db.Migrator().HasTable(&legacyServerSecurity{}) {
		return nil
	}
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	return db.Migrator().CreateTable(&legacyServerSecurity{})
}

func migrateSettings(db *gorm.DB) error {
	if !db.Migrator().HasTable(&models.Setting{}) {
		table := db
		if db.Dialector.Name() == "mysql" {
			table = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		if err := table.Migrator().CreateTable(&models.Setting{}); err != nil {
			return err
		}
	}
	if !db.Migrator().HasTable(&legacyServerSecurity{}) {
		return nil
	}
	// Commit the copy before dropping the old table. MySQL commits DDL
	// separately, so a retry must accept a previously copied identical record.
	if err := db.Transaction(copyServerSecuritySetting); err != nil {
		return err
	}
	// Keep DDL on the connection that holds the migration lock.
	return db.Exec("DROP TABLE IF EXISTS server_security").Error
}

func copyServerSecuritySetting(tx *gorm.DB) error {
	var old legacyServerSecurity
	if err := tx.Take(&old, "id=?", 1).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	value, err := json.Marshal(security.Record{
		Version: old.Version, ServerID: old.ServerID, Encrypted: old.Encrypted, Payload: old.Payload,
	})
	if err != nil {
		return err
	}
	var current models.Setting
	err = tx.Take(&current, "setting_key=?", models.ServerSecuritySettingKey).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return tx.Create(&models.Setting{Key: models.ServerSecuritySettingKey, Value: value}).Error
	case err != nil:
		return err
	case !bytes.Equal(current.Value, value):
		return errors.New("server.security differs from server_security; restore a consistent database backup")
	default:
		return nil
	}
}
