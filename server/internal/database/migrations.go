package database

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/memory-co/agentuse/server/internal/database/models"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// Add future migrations in order. A fresh installation starts at the current schema.
func migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{ID: InitialMigration, Migrate: createInitialSchema},
		{ID: "0002_node_routes", Migrate: func(tx *gorm.DB) error {
			if err := tx.Table("v2_views").Where("kind=?", "device").Update("kind", "node").Error; err != nil {
				return err
			}
			return tx.Table("v2_routers").Where("module=?", "device").Update("module", "node").Error
		}},
		{ID: "0003_providers", Migrate: func(tx *gorm.DB) error {
			m := tx.Migrator()
			if !m.HasTable(&models.Provider{}) {
				schema := tx.Session(&gorm.Session{NewDB: true})
				if tx.Dialector.Name() == "mysql" {
					schema = schema.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
				}
				if err := schema.Migrator().CreateTable(&models.Provider{}); err != nil {
					return err
				}
			}
			if m.HasColumn("v2_nodes", "cloud_profile_ref") {
				// A legacy CLI profile name conveys no authority and is never a provider UID.
				if err := tx.Exec("UPDATE v2_nodes SET cloud_profile_ref=NULL WHERE cloud_profile_ref IS NOT NULL").Error; err != nil {
					return err
				}
				return m.RenameColumn("v2_nodes", "cloud_profile_ref", "provider_id")
			}
			return nil
		}},
		{ID: "0004_provider_inventory", Migrate: func(tx *gorm.DB) error {
			m := tx.Migrator()
			if !m.HasColumn(&models.Provider{}, "Inventory") {
				return m.AddColumn(&models.Provider{}, "Inventory")
			}
			return nil
		}},
		{ID: "0005_remove_sql_views", Migrate: func(tx *gorm.DB) error {
			// These were projections only. Leave their source tables and saved UI views intact.
			if err := tx.Exec("DROP VIEW IF EXISTS v2_port_previews").Error; err != nil {
				return err
			}
			return tx.Exec("DROP VIEW IF EXISTS v2_client_inventory").Error
		}},
		{ID: "0006_channels", Migrate: migrateChannels},
		{ID: "0007_channel_nodes", Migrate: migrateChannelNodes},
	}
}

const migrationTable = "v2_schema_migrations"
const pendingImport = "pending_v1_import"

func migrate(db *gorm.DB) error {
	return withMigrationLock(db, runMigrations)
}

func withMigrationLock(db *gorm.DB, fn func(*gorm.DB) error) error {
	// Pin a connection: session migration locks must be released on that same
	// connection. MySQL DDL commits implicitly, so a transaction is not a lock.
	return db.Connection(func(conn *gorm.DB) error {
		switch db.Dialector.Name() {
		case "postgres":
			if err := conn.Exec("SELECT pg_advisory_lock(71968237410)").Error; err != nil {
				return err
			}
			defer conn.Exec("SELECT pg_advisory_unlock(71968237410)")
		case "mysql":
			var name string
			if err := conn.Raw("SELECT DATABASE()").Row().Scan(&name); err != nil {
				return err
			}
			digest := sha256.Sum256([]byte(name))
			name = "agentuse_migrate_" + hex.EncodeToString(digest[:16])
			var locked int
			if err := conn.Raw("SELECT GET_LOCK(?, 60)", name).Row().Scan(&locked); err != nil {
				return err
			}
			if locked != 1 {
				return fmt.Errorf("timed out acquiring database migration lock")
			}
			defer conn.Exec("SELECT RELEASE_LOCK(?)", name)

		case "sqlite":
			return conn.Transaction(fn)
		}
		if db.Dialector.Name() == "postgres" {
			return conn.Session(&gorm.Session{NewDB: true}).Transaction(fn)
		}
		return fn(conn.Session(&gorm.Session{NewDB: true}))
	})
}

func runMigrations(db *gorm.DB) error {
	db = db.Session(&gorm.Session{NewDB: true})
	var applied int64
	if db.Migrator().HasTable(migrationTable) {
		if err := db.Table(migrationTable).Count(&applied).Error; err != nil {
			return err
		}
	}
	if applied > 0 {
		var pending int64
		if err := db.Table(migrationTable).Where("id=?", pendingImport).Count(&pending).Error; err != nil {
			return err
		}
		if pending > 0 {
			return fmt.Errorf("incomplete v2 import: retry agentuse-server database import-v2 before starting")
		}
		if db.Migrator().HasTable("v2_clients") || db.Migrator().HasTable("v2_devices") {
			return fmt.Errorf("unsupported preview v2 schema: preserve the database and use an empty database or import the v1 export into a new database")
		}
	} else {
		if db.Migrator().HasTable("schema_migrations") || db.Migrator().HasTable("workspaces") {
			return fmt.Errorf("database v1 detected: stop all servers and run agentuse-server database export-v1 and database import-v2 before starting v2")
		}
		tables, err := db.Migrator().GetTables()
		if err != nil {
			return err
		}
		for _, table := range tables {
			if table == migrationTable || (db.Dialector.Name() == "sqlite" && strings.HasPrefix(table, "sqlite_")) {
				continue
			}
			return fmt.Errorf("unsupported database schema: preserve the existing data and select an empty database for a new installation")
		}
	}
	options := *gormigrate.DefaultOptions
	options.TableName = migrationTable
	options.ValidateUnknownMigrations = true
	// SQLite already runs inside its IMMEDIATE transaction. MySQL does not
	// promise transactional DDL; each completed step is recorded explicitly.
	err := gormigrate.New(db, &options, migrations()).Migrate()
	if errors.Is(err, gormigrate.ErrUnknownPastMigration) {
		return fmt.Errorf("unsupported migration history: this version requires an empty database for first startup: %w", err)
	}
	return err
}
