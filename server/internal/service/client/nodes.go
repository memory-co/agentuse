package client

import (
	"context"
	"errors"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func checkClientChildren(tx *gorm.DB, d agentuse.Device) error {
	if d.SN == "" {
		return nil
	}
	var count int64
	if err := tx.Model(&models.Node{}).Where("namespace=? AND parent_node_id=? AND (controllable=true OR created_by='ai')", d.WorkspaceID, d.SN).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return errors.New("remove managed children before disconnecting their Client")
	}
	return nil
}

// Connections authorize a pending key only. An enrolled Client cannot be
// moved to an unrelated SN by changing a foreign key.
func (s *Service) LinkNode(ctx context.Context, tx *gorm.DB, owner, id, node string, attach bool) error {
	ns := workspace.ID(ctx)
	q := tx.Model(&models.NodePending{}).Where("namespace=? AND client_id=? AND owner=? AND expires_at>?", ns, id, owner, s.Now().Unix())
	changes := map[string]any{"target_node_id": nil}
	if attach {
		var n models.Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("category").Where("namespace=? AND id=? AND owner=? AND client_id IS NULL", ns, node, owner).Take(&n).Error; err != nil {
			return database.RecordError(err)
		}
		changes["target_node_id"], changes["category"] = node, n.Category
		q = q.Where("target_node_id IS NULL")
	} else {
		q = q.Where("target_node_id=? AND target_locked=?", node, false)
	}
	r := q.Updates(changes)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return database.ErrResourceConflict
	}
	return nil
}
func (s *Service) UnlinkNode(ctx context.Context, tx *gorm.DB, node string) error {
	ns := workspace.ID(ctx)
	var count int64
	if err := tx.Model(&models.Node{}).Where("namespace=? AND id=? AND client_id IS NOT NULL", ns, node).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return errors.New("remove the registered Client before deleting its node")
	}
	if err := tx.Model(&models.NodePending{}).Where("namespace=? AND target_node_id=?", ns, node).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return database.ErrResourceConflict
	}
	return nil
}
