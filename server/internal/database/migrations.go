package database

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const InitialMigration = "0001_v4_run_file_outputs"

// V4 starts on an empty database. Pre-v4 migration histories are never replayed.
func migrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		// MySQL commits DDL separately. This marker makes interrupted v4
		// initialization distinguishable from unversioned existing tables.
		{ID: "0000_v4_schema_bootstrap", Migrate: func(*gorm.DB) error { return nil }},
		{ID: InitialMigration, Migrate: initializeV4},
		{ID: "0002_v4_browser_jwt", Migrate: migrateBrowserJWT},
		{ID: "0003_v4_assets", Migrate: migrateAssets},
		{ID: "0004_v4_workspace_items", Migrate: migrateItems},
		{ID: "0005_v4_conversation_members_inbox", Migrate: migrateConversationMembers},
		{ID: "0006_v4_agent_visibility", Migrate: migrateAgentVisibility},
		{ID: "0007_v4_server_security", Migrate: migrateServerSecurity},
		{ID: "0008_v4_device_visibility", Migrate: migrateDeviceVisibility},
		{ID: "0009_v4_settings", Migrate: migrateSettings},
		{ID: "0010_v4_item_followers", Migrate: migrateItemFollowers},
		{ID: "0011_v4_harness_packages", Migrate: migrateHarnessPackages},
		{ID: "0012_v4_custom_harness_names", Migrate: migrateCustomHarnessNames},
		{ID: "0013_v4_workspace_item_icon", Migrate: migrateWorkspaceItemIcon},
		{ID: "0014_v4_expand_workspace_item_icon", Migrate: migrateWorkspaceItemIconLength},
		{ID: "0015_v4_agent_roles", Migrate: requireAgentRolesSchema},
		{ID: "0016_v4_item_tags", Migrate: migrateItemTags},
		{ID: "0017_v4_item_comments", Migrate: migrateItemComments},
		{ID: "0018_v4_item_view_filters", Migrate: migrateItemViewFilters},
		{ID: "0019_v4_agent_assets", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			if !m.HasTable(&models.AgentAsset{}) || !m.HasColumn(&models.Asset{}, "DeletedAt") || !m.HasColumn(&models.Asset{}, "Visibility") || !m.HasColumn(&models.Asset{}, "Description") {
				return errors.New("agent assets require a fresh database or a manually migrated schema")
			}
			return nil
		}},
		{ID: "0020_v4_device_network", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			for _, field := range []string{"Hostname", "LocalIP", "PublicIPv4", "PublicIPv6"} {
				if !m.HasColumn(&models.Device{}, field) {
					if err := m.AddColumn(&models.Device{}, field); err != nil {
						return err
					}
				}
			}
			return nil
		}},
		{ID: "0021_v4_recent_agent_runs", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			if m.HasIndex(&models.Run{}, "runs_agent_recent") {
				return nil
			}
			return m.CreateIndex(&models.Run{}, "runs_agent_recent")
		}},
		{ID: "0022_v4_device_ports", Migrate: func(db *gorm.DB) error {
			if db.Dialector.Name() == "mysql" {
				db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
			}
			return db.AutoMigrate(&models.DevicePort{})
		}},
		{ID: "0023_v4_resource_metadata", Migrate: func(db *gorm.DB) error {
			if db.Dialector.Name() == "mysql" {
				db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
			}
			if !db.Migrator().HasColumn(&models.Device{}, "SN") {
				if err := db.Migrator().AddColumn(&models.Device{}, "SN"); err != nil {
					return err
				}
			}
			return db.AutoMigrate(&models.ResourceMetadata{})
		}},
		{ID: "0024_v4_port_history_ttl", Migrate: func(db *gorm.DB) error {
			if db.Dialector.Name() == "mysql" {
				db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
			}
			if err := db.AutoMigrate(&models.DevicePort{}, &models.DevicePortEvent{}); err != nil {
				return err
			}
			return db.Model(&models.DevicePort{}).Where("ttl_minutes = 0").Updates(map[string]any{
				"ttl_minutes": 60, "expires_at": gorm.Expr("CASE WHEN enabled THEN ? ELSE 0 END", time.Now().Add(time.Hour).Unix()),
			}).Error
		}},
		{ID: "0025_v4_device_metrics", Migrate: func(db *gorm.DB) error {
			if db.Migrator().HasColumn(&models.Device{}, "Metrics") {
				return nil
			}
			return db.Migrator().AddColumn(&models.Device{}, "Metrics")
		}},
		{ID: "0026_v4_metrics", Migrate: func(db *gorm.DB) error {
			if db.Dialector.Name() == "mysql" {
				db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
			}
			return db.AutoMigrate(&models.MetricSeries{}, &models.MetricSample{})
		}},
		{ID: "0027_v4_data_assets", Migrate: func(db *gorm.DB) error {
			m := db.Migrator()
			if !m.HasColumn(&models.Asset{}, "Code") {
				if err := m.AddColumn(&models.Asset{}, "Code"); err != nil {
					return err
				}
			}
			if !m.HasIndex(&models.Asset{}, "asset_code") {
				if err := m.CreateIndex(&models.Asset{}, "asset_code"); err != nil {
					return err
				}
			}
			return db.Model(&models.Asset{}).Where("kind=? AND code IS NULL", "database").UpdateColumn("code", gorm.Expr("id")).Error
		}},
		{ID: "0028_v4_pages", Migrate: func(db *gorm.DB) error {
			if db.Dialector.Name() == "mysql" {
				db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
			}
			return db.AutoMigrate(&models.Page{}, &models.PageAsset{}, &models.PagePublication{})
		}},
		{ID: "0029_page_origin", Migrate: func(db *gorm.DB) error {
			return db.AutoMigrate(&models.Page{})
		}},
	}
}

func requireAgentRolesSchema(db *gorm.DB) error {
	m := db.Migrator()
	if !m.HasColumn(&models.AgentVersion{}, "Manager") || !m.HasColumn(&models.AgentVersion{}, "Executors") ||
		m.HasColumn("agent_versions", "device_id") || !m.HasTable(&models.ConversationAgentBinding{}) {
		return errors.New("Agent manager/executor schema requires a fresh database or a manually migrated schema")
	}
	return nil
}

func migrateWorkspaceItemIcon(db *gorm.DB) error {
	m := db.Migrator()
	if m.HasColumn(&models.Workspace{}, "ItemIcon") {
		return nil
	}
	return m.AddColumn(&models.Workspace{}, "ItemIcon")
}

func migrateWorkspaceItemIconLength(db *gorm.DB) error {
	// SQLite does not enforce VARCHAR lengths.
	if db.Dialector.Name() == "sqlite" {
		return nil
	}
	return db.Migrator().AlterColumn(&models.Workspace{}, "ItemIcon")
}

func migrateHarnessPackages(db *gorm.DB) error {
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	return db.AutoMigrate(&models.Harness{}, &models.HarnessVersion{})
}

func migrateCustomHarnessNames(db *gorm.DB) error {
	const formerBuiltinScope = "_platform-harnesses"
	var items []models.Harness
	if err := db.Where("scope_id<>?", formerBuiltinScope).Find(&items).Error; err != nil {
		return err
	}
	names := make(map[string]bool, len(items))
	for _, item := range items {
		if adapterarchive.BuiltinName(item.Name) || names[item.Name] {
			return fmt.Errorf("resolve the conflicting custom harness name %q before upgrading", item.Name)
		}
		names[item.Name] = true
	}
	legacySelection := db.Migrator().HasTable("workspace_harnesses")
	if err := db.Transaction(func(tx *gorm.DB) error {
		if legacySelection {
			var picks []struct{ WorkspaceID, Name, VersionID string }
			if err := tx.Table("workspace_harnesses").Find(&picks).Error; err != nil {
				return err
			}
			for _, pick := range picks {
				if err := tx.Exec(`UPDATE harnesses SET default_version_id=?
					WHERE scope_id=? AND name=? AND EXISTS
					(SELECT 1 FROM harness_versions WHERE id=? AND harness_id=harnesses.id)`,
					pick.VersionID, pick.WorkspaceID, pick.Name, pick.VersionID).Error; err != nil {
					return err
				}
			}
		}
		for _, query := range []string{
			"DELETE FROM harness_versions WHERE harness_id IN (SELECT id FROM harnesses WHERE scope_id=?)",
			"DELETE FROM harnesses WHERE scope_id=?",
			"DELETE FROM file_use WHERE workspace_id=? AND scope_kind='harness'",
		} {
			if err := tx.Exec(query, formerBuiltinScope).Error; err != nil {
				return err
			}
		}
		const builtinNames = "('agy','claude','claudecode','codex','pi')"
		if err := tx.Exec("UPDATE device_harnesses SET version=NULL,harness_revision='' WHERE harness IN " + builtinNames).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE runs SET harness_revision='' WHERE harness IN " + builtinNames).Error
	}); err != nil {
		return err
	}
	m := db.Migrator()
	if !m.HasIndex(&models.Harness{}, "harness_name") {
		if err := m.CreateIndex(&models.Harness{}, "harness_name"); err != nil {
			return err
		}
	}
	if !m.HasIndex(&models.Harness{}, "harness_workspace") {
		if err := m.CreateIndex(&models.Harness{}, "harness_workspace"); err != nil {
			return err
		}
	}
	if m.HasIndex(&models.Harness{}, "harness_scope_name") {
		if err := m.DropIndex(&models.Harness{}, "harness_scope_name"); err != nil {
			return err
		}
	}
	if legacySelection {
		return m.DropTable("workspace_harnesses")
	}
	return nil
}

func migrateItemComments(db *gorm.DB) error {
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	return db.AutoMigrate(&models.IssueUpdate{}, &models.ConversationRunDelegation{})
}

func migrateItemTags(db *gorm.DB) error {
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	return db.AutoMigrate(&models.ItemTag{}, &models.ItemTagAssignment{})
}

func migrateItemFollowers(db *gorm.DB) error {
	if db.Dialector.Name() == "mysql" {
		db = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	return db.AutoMigrate(&models.ItemFollower{})
}

func migrateDeviceVisibility(db *gorm.DB) error {
	m := db.Migrator()
	if m.HasColumn(&models.Device{}, "Visibility") {
		return nil
	}
	return m.AddColumn(&models.Device{}, "Visibility")
}

func migrateAgentVisibility(db *gorm.DB) error {
	if db.Migrator().HasColumn(&models.Agent{}, "Visibility") {
		return nil
	}
	return db.Exec("ALTER TABLE agents ADD COLUMN visibility VARCHAR(16) NOT NULL DEFAULT 'private'").Error
}

func migrateBrowserJWT(db *gorm.DB) error {
	m := db.Migrator()
	if !m.HasColumn(&models.User{}, "AuthVersion") {
		if err := m.AddColumn(&models.User{}, "AuthVersion"); err != nil {
			return err
		}
	}
	return db.Exec("DROP TABLE IF EXISTS browser_sessions").Error
}

func initializeV4(db *gorm.DB) error {
	tableModels := []any{
		&models.Workspace{}, &models.WorkspaceMember{}, &models.User{}, &models.Device{}, &models.DeviceHarness{}, &models.DeviceCapability{}, &models.DeviceCertificate{},
		&models.Conversation{}, &models.ConversationAgentBinding{}, &models.Message{}, &models.ConversationRound{}, &models.Agent{}, &models.AgentVersion{}, &models.AgentAsset{},
		&models.File{}, &models.FileUse{}, &models.Run{}, &models.RunFileOutput{}, &models.RunInput{}, &models.RunEvent{}, &models.RunRequest{}, &models.RunControl{},
		&models.Issue{}, &models.ItemRelation{}, &models.IssueVersion{}, &models.IssueUpdate{}, &models.IssueUpdateMessage{}, &models.ServerUpgrade{},
		&models.Asset{}, &models.View{}, &models.TransactionLock{},
	}
	for _, model := range tableModels {
		query := db.Session(&gorm.Session{NewDB: true})
		if query.Migrator().HasTable(model) {
			continue
		}
		if db.Dialector.Name() == "mysql" {
			query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		switch model.(type) {
		case *models.FileUse, *models.RunFileOutput:
			config := *query.Config
			config.DisableForeignKeyConstraintWhenMigrating = false
			query.Config = &config
		}
		if err := query.Migrator().CreateTable(model); err != nil {
			return fmt.Errorf("initialize %T: %w", model, err)
		}
	}
	for _, index := range []struct{ name, table, columns string }{
		{"conversations_workspace_parent", "conversations", "workspace_id,parent_conversation_id,created_at,id"},
		{"messages_workspace_conversation", "messages", "workspace_id,conversation_id,seq"},
		{"issues_workspace_active", "issues", "workspace_id,deleted_at,issue_id"},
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
