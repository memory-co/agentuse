package database

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const InitialMigration = "0001_v4_schema"
const instanceUsersMigration = "0002_instance_users"
const emailLoginMigration = "0003_email_login"

// V4 starts on an empty database. Pre-v4 migration histories are never replayed.
func migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		// MySQL commits DDL separately. This marker makes interrupted v4
		// initialization distinguishable from unversioned existing tables.
		{ID: "0000_v4_schema_bootstrap", Migrate: func(*gorm.DB) error { return nil }},
		{ID: InitialMigration, Migrate: initializeV4},
		{ID: instanceUsersMigration, Migrate: removeUserWorkspaceColumn},
		{ID: emailLoginMigration, Migrate: addEmailLogin},
	}
}

func addEmailLogin(db *gorm.DB) error {
	migrator := db.Migrator()
	for _, field := range []string{"Email", "OneTimePasswordHash", "PasswordHash"} {
		if !migrator.HasColumn(&models.User{}, field) {
			if err := migrator.AddColumn(&models.User{}, field); err != nil {
				return err
			}
		}
	}
	if !migrator.HasIndex(&models.User{}, "users_email") {
		if err := migrator.CreateIndex(&models.User{}, "users_email"); err != nil {
			return err
		}
	}
	if !migrator.HasTable(&models.BrowserSession{}) {
		query := db
		if db.Dialector.Name() == "mysql" {
			query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		return query.Migrator().CreateTable(&models.BrowserSession{})
	}
	return nil
}

func removeUserWorkspaceColumn(db *gorm.DB) error {
	migrator := db.Migrator()
	if !migrator.HasColumn(&models.User{}, "workspace_id") {
		return nil
	}
	// SQLite requires indexes on the column to be removed before DROP COLUMN.
	const index = "idx_users_workspace_id"
	if migrator.HasIndex(&models.User{}, index) {
		if err := migrator.DropIndex(&models.User{}, index); err != nil {
			return err
		}
	}
	return db.Exec("ALTER TABLE users DROP COLUMN workspace_id").Error
}

func initializeV4(db *gorm.DB) error {
	tableModels := []any{
		&models.Workspace{}, &models.WorkspaceMember{}, &models.User{}, &models.Device{}, &models.DeviceHarness{}, &models.DeviceCapability{}, &models.DeviceCertificate{},
		&models.Conversation{}, &models.Message{}, &models.ConversationRound{}, &models.Agent{}, &models.AgentVersion{}, &models.AgentVersionSkill{},
		&models.Skill{}, &models.SkillVersion{}, &models.Attachment{}, &models.Run{}, &models.RunInput{}, &models.RunEvent{}, &models.RunRequest{}, &models.RunControl{},
		&models.IssueNumber{}, &models.Issue{}, &models.IssueVersion{}, &models.IssueUpdate{}, &models.IssueUpdateMessage{}, &models.ServerUpgrade{},
		&models.AssetReference{}, &models.View{}, &models.TransactionLock{},
	}
	for _, model := range tableModels {
		query := db.Session(&gorm.Session{NewDB: true})
		if query.Migrator().HasTable(model) {
			continue
		}
		if db.Dialector.Name() == "mysql" {
			query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		if err := query.Migrator().CreateTable(model); err != nil {
			return fmt.Errorf("initialize %T: %w", model, err)
		}
	}
	for _, index := range []struct{ name, table, columns string }{
		{"conversations_workspace_parent", "conversations", "workspace_id,parent_conversation_id,created_at,id"},
		{"messages_workspace_conversation", "messages", "workspace_id,conversation_id,seq"},
		{"issues_workspace_parent", "issues", "workspace_id,parent_issue_id,issue_id"},
		{"runs_workspace_conversation", "runs", "workspace_id,conversation_id,created_at,id"},
		{"runs_workspace_updated", "runs", "workspace_id,updated_at"},
		{"run_events_run_page", "run_events", "conversation_id,run_id,id"},
	} {
		if !db.Migrator().HasIndex(index.table, index.name) {
			if err := db.Exec(fmt.Sprintf("CREATE INDEX %s ON %s (%s)", index.name, index.table, index.columns)).Error; err != nil {
				return err
			}
		}
	}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.Workspace{ID: workspace.DefaultID, Name: "Default", CreatedAt: time.Now().Unix()}).Error; err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.TransactionLock{ID: 1}).Error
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
		return fmt.Errorf("AgentUse v4 requires an empty database for first startup: %w", err)
	}
	return err
}
