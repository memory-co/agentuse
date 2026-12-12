package database

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Add future migrations in order. A fresh installation starts at the current schema.
func migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{ID: InitialMigration, Migrate: createInitialSchema},
		{ID: "0002_coordination_plan", Migrate: func(db *gorm.DB) error {
			// Fresh installations already create the column from the current model.
			m := db.Migrator()
			if m.HasColumn(&models.ConversationAgentBinding{}, "CoordinationPlan") {
				return nil
			}
			return m.AddColumn(&models.ConversationAgentBinding{}, "CoordinationPlan")
		}},
		{ID: "0003_device_harness_access", Migrate: migrateDeviceHarnessAccess},
		{ID: "0004_run_event_archive", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			run := &models.Run{}
			for _, column := range []string{"EventArchiveID", "EventMinSeq", "EventMaxSeq"} {
				if !m.HasColumn(run, column) {
					if err := m.AddColumn(run, column); err != nil {
						return err
					}
				}
			}
			for _, name := range []string{"runs_event_source", "runs_archive_pending"} {
				if !m.HasIndex(run, name) {
					if err := m.CreateIndex(run, name); err != nil {
						return err
					}
				}
			}
			return nil
		}},
	}
}

// An enabled switch was never consent to share the runtime with the namespace.
// Give each existing installation a key without creating any grants.
func migrateDeviceHarnessAccess(db *gorm.DB) error {
	m := db.Migrator()
	h := &models.DeviceHarness{}
	if !m.HasColumn(h, "ID") {
		if err := m.AddColumn(h, "ID"); err != nil {
			return err
		}
	}
	var rows []models.DeviceHarness
	if err := db.Select("device_id", "harness").Where("id = ?", "").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := db.Model(h).Where("device_id=? AND harness=?", row.DeviceID, row.Harness).
			UpdateColumn("id", identity.NewID("dh_")).Error; err != nil {
			return err
		}
	}
	if !m.HasIndex(h, "device_harnesses_id") {
		if err := m.CreateIndex(h, "device_harnesses_id"); err != nil {
			return err
		}
	}
	if m.HasColumn(h, "enabled") {
		// Native DROP COLUMN retains secondary indexes on SQLite.
		return db.Exec("ALTER TABLE device_harnesses DROP COLUMN enabled").Error
	}
	return nil
}

func migrate(db *gorm.DB) error {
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
			return conn.Transaction(runMigrations)
		}
		if db.Dialector.Name() == "postgres" {
			return conn.Session(&gorm.Session{NewDB: true}).Transaction(runMigrations)
		}
		return runMigrations(conn)
	})
}

func runMigrations(db *gorm.DB) error {
	db = db.Session(&gorm.Session{NewDB: true})
	var applied int64
	if db.Migrator().HasTable("schema_migrations") {
		if err := db.Table("schema_migrations").Count(&applied).Error; err != nil {
			return err
		}
	}
	if applied == 0 {
		tables, err := db.Migrator().GetTables()
		if err != nil {
			return err
		}
		for _, table := range tables {
			if table == "schema_migrations" || (db.Dialector.Name() == "sqlite" && strings.HasPrefix(table, "sqlite_")) {
				continue
			}
			return fmt.Errorf("unsupported database schema: reset the database before starting this version")
		}
	}
	options := *gormigrate.DefaultOptions
	options.TableName = "schema_migrations"
	options.ValidateUnknownMigrations = true
	// SQLite already runs inside its IMMEDIATE transaction. MySQL does not
	// promise transactional DDL; each completed step is recorded explicitly.
	err := gormigrate.New(db, &options, migrations()).Migrate()
	if errors.Is(err, gormigrate.ErrUnknownPastMigration) {
		return fmt.Errorf("unsupported migration history: this version requires an empty database for first startup: %w", err)
	}
	return err
}
