package database

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Convert the old workspace-wide use flag once. An interrupted MySQL DDL
// migration can safely run again without replacing a more recent grant.
func migratePermissions(db *gorm.DB) error {
	ddl := db
	if db.Dialector.Name() == "mysql" {
		ddl = db.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
	}
	if err := ddl.AutoMigrate(&models.ResourcePermission{}); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, src := range []struct{ kind, table, owner, active string }{
		{"agents", "agents", "user_id", "deleted_at IS NULL"},
		{"devices", "devices", "user_id", ""},
		{"assets", "asset", "owner", "deleted_at IS NULL AND conversation_id=''"},
	} {
		if !db.Migrator().HasTable(src.table) || !db.Migrator().HasColumn(src.table, "visibility") {
			continue
		}
		last := ""
		for {
			var rows []struct{ WorkspaceID, ID, Creator string }
			q := db.Table(src.table).Select("workspace_id,id,"+src.owner+" AS creator").Where("visibility=? AND id>?", "workspace", last)
			if src.active != "" {
				q = q.Where(src.active)
			}
			if err := q.Order("id").Limit(100).Scan(&rows).Error; err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			grants := make([]models.ResourcePermission, 0, len(rows))
			for _, r := range rows {
				grants = append(grants, models.ResourcePermission{WorkspaceID: r.WorkspaceID, ResourceType: src.kind, ResourceID: r.ID, SubjectType: "NamespaceMembers", SubjectID: r.WorkspaceID, Role: "user", CreatedBy: r.Creator, CreatedAt: now})
				last = r.ID
			}
			if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&grants).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
