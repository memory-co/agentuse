package database

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func migrateAssets(db *gorm.DB) error {
	if !db.Migrator().HasTable(&models.Asset{}) {
		query := db
		if db.Dialector.Name() == "mysql" {
			query = query.Set("gorm:table_options", "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin")
		}
		if err := query.Migrator().CreateTable(&models.Asset{}); err != nil {
			return err
		}
	}
	if !db.Migrator().HasTable("asset_references") {
		return nil
	}
	pathHash := fmt.Sprintf("%x", sha256.Sum256([]byte(models.AssetContentPath)))
	var rows []models.Asset
	result := db.Table("asset_references").Select("id,workspace_id,kind,name,owner,conversation_id,attachment_id,created_at").Where("kind=?", "artifact").FindInBatches(&rows, 100, func(_ *gorm.DB, _ int) error {
		for _, row := range rows {
			var source models.FileUse
			err := db.Take(&source, "workspace_id=? AND scope_kind=? AND scope_id=? AND id=? AND file_sha256 IS NOT NULL",
				row.WorkspaceID, "conversation", row.ConversationID, row.AttachmentID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue // These stale references were already hidden by the old asset list.
			}
			if err != nil {
				return err
			}
			// Derive a stable ID for a retry after nontransactional MySQL DDL.
			use := models.FileUse{ID: "asset:" + row.ID, WorkspaceID: row.WorkspaceID, ScopeKind: models.AssetScopeKind,
				ScopeID: row.ID, Path: models.AssetContentPath, PathHash: pathHash, Version: 1,
				FileSHA256: source.FileSHA256, Filename: source.Filename, ContentType: source.ContentType,
				CreatedAt: row.CreatedAt, CreatedBy: row.Owner}
			if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&use).Error; err != nil {
				return err
			}
			row.Kind, row.Visibility = "file", "private"
			row.UpdatedAt = row.CreatedAt
			if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return result.Error
}
