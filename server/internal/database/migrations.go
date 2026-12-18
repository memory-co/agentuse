package database

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Add future migrations in order. A fresh installation starts at the current schema.
func migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		{ID: InitialMigration, Migrate: createInitialSchema},
		{ID: "0002_agent_avatar", Migrate: func(db *gorm.DB) error {
			// Fresh installations already use the current model in the baseline.
			if db.Migrator().HasColumn(&models.AgentVersion{}, "Avatar") {
				return nil
			}
			return db.Migrator().AddColumn(&models.AgentVersion{}, "Avatar")
		}},
		{ID: "0003_decisions", Migrate: migrateDecisions},
		{ID: "0004_decision_continuations", Migrate: func(db *gorm.DB) error {
			m, d := db.Migrator(), &models.Decision{}
			for _, col := range []string{"Deferred", "ResumeMessageID", "ResumeRunID"} {
				if !m.HasColumn(d, col) {
					if err := m.AddColumn(d, col); err != nil {
						return err
					}
				}
			}
			if !m.HasIndex(d, "decisions_resume_message") {
				return m.CreateIndex(d, "decisions_resume_message")
			}
			return nil
		}},
		{ID: "0005_device_harness_models", Migrate: addHarnessColumns("Models", "DefaultModel")},
		{ID: "0006_conversation_voice_calls", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			if m.HasTable(&models.ConversationVoiceCall{}) {
				return nil
			}
			return m.CreateTable(&models.ConversationVoiceCall{})
		}},
		{ID: "0007_device_harness_usage", Migrate: addHarnessColumns("Usage", "UsageUpdatedAt")},
		{ID: "0008_voice_messages", Migrate: func(db *gorm.DB) error {
			m, msg := db.Migrator(), &models.Message{}
			for _, col := range []string{"Source", "VoiceCallID", "VoiceItemID"} {
				if !m.HasColumn(msg, col) {
					if err := m.AddColumn(msg, col); err != nil {
						return err
					}
				}
			}
			if !m.HasIndex(msg, "messages_voice_item") {
				return m.CreateIndex(msg, "messages_voice_item")
			}
			return nil
		}},
		{ID: "0009_server_exports", Migrate: func(db *gorm.DB) error {
			if db.Migrator().HasTable(&models.ServerExport{}) {
				return nil
			}
			return db.Migrator().CreateTable(&models.ServerExport{})
		}},
		{ID: "0010_workspace_navigation", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			if m.HasColumn(&models.Workspace{}, "Navigation") {
				return nil
			}
			return m.AddColumn(&models.Workspace{}, "Navigation")
		}},
		{ID: "0011_nodes_ingresses", Migrate: migrateNodes},
		{ID: "0012_node_details", Migrate: inlineNodeDetails},
        {ID: "0013_operations", Migrate: migrateOperations},
	}
}

func addHarnessColumns(columns ...string) gormigrate.MigrateFunc {
	return func(db *gorm.DB) error {
		m, h := db.Migrator(), &models.DeviceHarness{}
		for _, column := range columns {
			if !m.HasColumn(h, column) {
				if err := m.AddColumn(h, column); err != nil {
					return err
				}
			}
		}
		return nil
	}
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
