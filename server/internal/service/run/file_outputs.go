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
		INSERT INTO v2_run_file_outputs(namespace,run_id,file_use_id)
		SELECT r.namespace,r.id,f.id
		FROM v2_runs r
		JOIN v2_file_use f ON f.namespace=r.namespace AND f.scope_kind='conversation' AND f.scope_id=r.conversation_id
		WHERE r.namespace=? AND r.id=? AND f.id=? AND f.file_sha256 IS NOT NULL`,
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
	return tx.WithContext(ctx).Where("namespace=? AND file_use_id=?", workspace.ID(ctx), fileUseID).
		Delete(&models.RunFileOutput{}).Error
}
