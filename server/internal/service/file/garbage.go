package file

import (
	"context"
	"errors"
	"path"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

const unreferenced = `NOT EXISTS (SELECT 1 FROM file_use WHERE file_use.file_sha256=file.sha256)`

// CollectGarbage finds objects without references, including uploads whose metadata
// transaction failed. Each candidate is rechecked under the same lock as PutUse.
func (s *Service) CollectGarbage(ctx context.Context, db *gorm.DB) error {
	var blobs []models.File
	if err := db.WithContext(ctx).Where(unreferenced).Find(&blobs).Error; err != nil {
		return err
	}
	objects, err := s.backend.List(ctx, blobPrefix)
	if err != nil {
		return err
	}
	for _, object := range objects {
		digest := path.Base(object.Path)
		if !validDigest(digest) || object.Path != blobPath(digest) {
			continue
		}
		var exists int64
		if err := db.WithContext(ctx).Model(&models.File{}).Where("sha256=?", digest).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			blobs = append(blobs, models.File{SHA256: digest, StoragePath: object.Path})
		}
	}
	var failures error
	for _, blob := range blobs {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		failures = errors.Join(failures, s.collectBlob(ctx, db, blob))
	}
	return failures
}

func (s *Service) collectBlob(ctx context.Context, db *gorm.DB, blob models.File) error {
	tx, err := database.Begin(ctx, db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var uses int64
	if err := tx.Model(&models.FileUse{}).Where("file_sha256=?", blob.SHA256).Count(&uses).Error; err != nil || uses != 0 {
		return err
	}
	if err := s.backend.Delete(ctx, blob.StoragePath); err != nil {
		return err
	}
	if err := tx.Delete(&models.File{}, "sha256=?", blob.SHA256).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}
