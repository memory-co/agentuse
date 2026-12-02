package database

import (
	"fmt"
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/memory-co/agentuse/internal/workspace"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Workspace struct {
	ID        string `gorm:"size:128;primaryKey"`
	Name      string `gorm:"size:191;not null"`
	CreatedBy string `gorm:"size:128;not null"`
	CreatedAt int64  `gorm:"autoCreateTime:false;not null"`
}

type WorkspaceMember struct {
	WorkspaceID string `gorm:"size:128;primaryKey"`
	UserID      string `gorm:"size:128;primaryKey;index:workspace_members_user"`
	Role        string `gorm:"size:16;not null"`
}

const WorkspaceMigration = "0008_workspaces"

func workspaceMigration() *gormigrate.Migration {
	return &gormigrate.Migration{ID: WorkspaceMigration, Migrate: func(db *gorm.DB) error {
		for _, model := range []any{&Workspace{}, &WorkspaceMember{}} {
			if !db.Migrator().HasTable(model) {
				query := db.Session(&gorm.Session{NewDB: true})
				if db.Dialector.Name() == "mysql" {
					query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
				}
				if err := query.Migrator().CreateTable(model); err != nil {
					return err
				}
			}
		}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&Workspace{ID: workspace.DefaultID, Name: "Default", CreatedAt: time.Now().Unix()}).Error; err != nil {
			return err
		}
		tables := []string{
			"users", "devices", "device_harnesses", "device_capabilities", "device_certificates",
			"conversations", "messages", "conversation_rounds", "attachments",
			"agents", "agent_versions", "agent_version_skills", "skills", "skill_versions",
			"runs", "run_inputs", "run_events", "run_requests", "run_controls",
			"issue_numbers", "issues", "issue_versions", "issue_updates", "issue_update_messages", "server_upgrades",
		}
		for _, table := range tables {
			if !db.Migrator().HasColumn(table, "workspace_id") {
				column := "VARCHAR(128)"
				if db.Dialector.Name() == "mysql" {
					column += " CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"
				}
				if err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN workspace_id %s NOT NULL DEFAULT 'default'", table, column)).Error; err != nil {
					return err
				}
			}
			name := table + "_workspace"
			if !db.Migrator().HasIndex(table, name) {
				if err := db.Exec(fmt.Sprintf("CREATE INDEX %s ON %s (workspace_id)", name, table)).Error; err != nil {
					return err
				}
			}
		}
		for _, index := range []struct{ name, table, columns string }{
			{"conversations_workspace_parent", "conversations", "workspace_id,parent_conversation_id,created_at,id"},
			{"messages_workspace_conversation", "messages", "workspace_id,conversation_id,seq"},
			{"issues_workspace_parent", "issues", "workspace_id,parent_issue_id,issue_id"},
			{"runs_workspace_conversation", "runs", "workspace_id,conversation_id,created_at,id"},
		} {
			if !db.Migrator().HasIndex(index.table, index.name) {
				if err := db.Exec(fmt.Sprintf("CREATE INDEX %s ON %s (%s)", index.name, index.table, index.columns)).Error; err != nil {
					return err
				}
			}
		}
		if !db.Migrator().HasColumn("attachments", "legacy_storage") {
			if err := db.Exec("ALTER TABLE attachments ADD COLUMN legacy_storage INTEGER NOT NULL DEFAULT 1").Error; err != nil {
				return err
			}
		}
		return db.Exec(`INSERT INTO workspace_members(workspace_id,user_id,role)
			SELECT ?,u.id,u.role FROM users u WHERE NOT EXISTS
			(SELECT 1 FROM workspace_members m WHERE m.workspace_id=? AND m.user_id=u.id)`, workspace.DefaultID, workspace.DefaultID).Error
	}}
}
