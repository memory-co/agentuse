package database

import (
	"time"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func migrateItems(db *gorm.DB) error {
	m := db.Migrator()
	for _, field := range []struct {
		model  any
		column string
	}{
		{&models.Workspace{}, "ItemCode"},
		{&models.Workspace{}, "ItemName"},
		{&models.Issue{}, "DeletedAt"},
	} {
		if !m.HasColumn(field.model, field.column) {
			if err := m.AddColumn(field.model, field.column); err != nil {
				return err
			}
		}
	}
	if !m.HasTable(&models.ItemRelation{}) {
		query := db
		if db.Dialector.Name() == "mysql" {
			query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		if err := query.Migrator().CreateTable(&models.ItemRelation{}); err != nil {
			return err
		}
	}

	if m.HasColumn(&models.Issue{}, "parent_issue_id") {
		pairs := []models.ItemRelation{}
		if err := db.Table("issues child").
			Select(`child.workspace_id, child.created_at,
				CASE WHEN child.issue_id < parent.issue_id THEN child.issue_id ELSE parent.issue_id END AS item_id,
				CASE WHEN child.issue_id < parent.issue_id THEN parent.issue_id ELSE child.issue_id END AS related_item_id`).
			Joins("JOIN issues parent ON parent.workspace_id=child.workspace_id AND parent.issue_id=child.parent_issue_id").
			Where("child.issue_id<>parent.issue_id").Scan(&pairs).Error; err != nil {
			return err
		}
		if len(pairs) > 0 {
			if err := db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&pairs, 100).Error; err != nil {
				return err
			}
		}
		for _, index := range []string{"issues_workspace_parent", "issues_parent_v4"} {
			if m.HasIndex(&models.Issue{}, index) {
				if err := m.DropIndex(&models.Issue{}, index); err != nil {
					return err
				}
			}
		}
		if err := db.Exec("ALTER TABLE issues DROP COLUMN parent_issue_id").Error; err != nil {
			return err
		}
	}

	if m.HasTable("issue_numbers") {
		// Old hard-deleted items only have an ID. Preserve it as a tombstone
		// before removing the reservations table so old links stay invalid.
		if err := db.Exec(`INSERT INTO issues (workspace_id, issue_id, title, owner, status, version, created_at, updated_at, deleted_at)
			SELECT n.workspace_id, n.issue_id, '', '', 'closed', 0, 0, 0, ? FROM issue_numbers n
			WHERE NOT EXISTS (SELECT 1 FROM issues i WHERE i.issue_id=n.issue_id)`, time.Now().Unix()).Error; err != nil {
			return err
		}
		if err := db.Exec("DROP TABLE issue_numbers").Error; err != nil {
			return err
		}
	}
	if !m.HasIndex(&models.Issue{}, "issues_workspace_active") {
		return db.Exec("CREATE INDEX issues_workspace_active ON issues (workspace_id,deleted_at,issue_id)").Error
	}
	return nil
}
