package file

import (
	"context"
	"errors"
	"strings"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

const unreferenced = `NOT EXISTS (SELECT 1 FROM file_use
	WHERE file_use.workspace_id=file.workspace_id AND file_use.file_sha256=file.sha256)`

type garbageCandidate struct {
	workspaceID string
	digest      string
	key         string
}

// CollectGarbage finds objects without references, including uploads whose metadata
// transaction failed. Each candidate is rechecked under the same lock as PutUse.
func (s *Service) CollectGarbage(ctx context.Context, db *gorm.DB) error {
	var blobs []models.File
	if err := db.WithContext(ctx).Where(unreferenced).Find(&blobs).Error; err != nil {
		return err
	}
	candidates := make(map[garbageCandidate]struct{}, len(blobs))
	for _, blob := range blobs {
		if key, err := s.storedKey(blob); err == nil {
			candidates[garbageCandidate{blob.WorkspaceID, blob.SHA256, key}] = struct{}{}
		}
	}
	objects, err := s.backend.List(ctx, blobPrefix)
	if err != nil {
		return err
	}
	for _, object := range objects {
		parts := strings.Split(strings.TrimPrefix(object.Path, blobPrefix), "/")
		if len(parts) != 4 {
			continue
		}
		workspaceID, digest := parts[0], parts[3]
		key, err := blobKey(workspaceID, digest)
		if err != nil || key != object.Path {
			continue
		}
		var exists int64
		if err := db.WithContext(ctx).Model(&models.File{}).Where("workspace_id=? AND sha256=?", workspaceID, digest).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			candidates[garbageCandidate{workspaceID, digest, key}] = struct{}{}
		}
	}
	var failures error
	for candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		failures = errors.Join(failures, s.collectBlob(ctx, db, candidate))
	}
	return failures
}

func (s *Service) collectBlob(ctx context.Context, db *gorm.DB, candidate garbageCandidate) error {
	tx, err := database.Begin(ctx, db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var blob models.File
	err = tx.Take(&blob, "workspace_id=? AND sha256=?", candidate.workspaceID, candidate.digest).Error
	if err == nil {
		if key, err := s.storedKey(blob); err != nil || key != candidate.key {
			return nil
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	var uses int64
	if err := tx.Model(&models.FileUse{}).
		Where("workspace_id=? AND file_sha256=?", candidate.workspaceID, candidate.digest).
		Count(&uses).Error; err != nil || uses != 0 {
		return err
	}
	if err := s.backend.Delete(ctx, candidate.key); err != nil {
		return err
	}
	if err := tx.Delete(&models.File{}, "workspace_id=? AND sha256=?", candidate.workspaceID, candidate.digest).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}
