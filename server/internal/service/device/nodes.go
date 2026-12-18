package device

import (
	"context"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// LinkNode changes only the verified registration's placement. A node grant
// must never grant control of another user's execution credentials.
func (s *Service) LinkNode(ctx context.Context, tx *gorm.DB, owner, id, node string, attach bool) error {
	q := tx.Model(&models.Device{}).Where("workspace_id=? AND id=? AND user_id=?", workspace.ID(ctx), id, owner)
	var target *string
	if attach {
		q = q.Where("node_id IS NULL")
		target = &node
	} else {
		q = q.Where("node_id=?", node)
	}
	r := q.Update("node_id", target)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return database.ErrResourceConflict
	}
	return nil
}

func (s *Service) UnlinkNode(ctx context.Context, tx *gorm.DB, node string) error {
	return tx.Model(&models.Device{}).Where("workspace_id=? AND node_id=?", workspace.ID(ctx), node).Update("node_id", nil).Error
}
