package run

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// AddFileOutput records a fixed file version in the caller's publication transaction.
func (s *Service) AddFileOutput(ctx context.Context, tx *gorm.DB, runID, fileUseID string) error {
	// Bind attribution to the matching immutable file in the same statement.
	result := tx.WithContext(ctx).Exec(`
		INSERT INTO run_file_outputs(workspace_id,run_id,file_use_id)
		SELECT r.workspace_id,r.id,f.id
		FROM runs r
		JOIN file_use f ON f.workspace_id=r.workspace_id AND f.scope_kind='conversation' AND f.scope_id=r.conversation_id
		WHERE r.workspace_id=? AND r.id=? AND f.id=? AND f.file_sha256 IS NOT NULL`,
		workspace.ID(ctx), runID, fileUseID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return database.ErrNotFound
	}
	return nil
}

// RemoveFileOutput releases attribution before an unpinned version is deleted.
func (s *Service) RemoveFileOutput(ctx context.Context, tx *gorm.DB, fileUseID string) error {
	return tx.WithContext(ctx).Where("workspace_id=? AND file_use_id=?", workspace.ID(ctx), fileUseID).
		Delete(&models.RunFileOutput{}).Error
}
