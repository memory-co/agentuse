package database

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestFileSnapshotAllowsConcurrentWrites(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "snapshot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err = db.ReadSnapshot(ctx, func(tx *gorm.DB) error {
		var before, after int64
		if err := tx.Model(&models.Workspace{}).Count(&before).Error; err != nil {
			return err
		}
		if err := db.Connection().WithContext(ctx).Create(&models.Workspace{ID: "new", Name: "New"}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.Workspace{}).Count(&after).Error; err != nil {
			return err
		}
		if before != 1 || after != before {
			t.Errorf("snapshot changed from %d to %d", before, after)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
