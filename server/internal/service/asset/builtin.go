package asset

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

const BuiltinCode = "agentuse"

// Initialize also covers namespaces created before data assets were introduced.
func (s *Service) Initialize(ctx context.Context) error {
	var spaces []string
	if err := s.DB.WithContext(ctx).Table("workspaces w").Where("NOT EXISTS (SELECT 1 FROM asset a WHERE a.workspace_id=w.id AND a.code=?)", BuiltinCode).Pluck("w.id", &spaces).Error; err != nil {
		return err
	}
	for _, space := range spaces {
		tx, err := database.Begin(ctx, s.DB)
		if err != nil {
			return err
		}
		if err = s.Seed(ctx, tx, space); err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit().Error; err != nil {
			return err
		}
	}
	return nil
}

// Seed runs under the same writer lock as workspace creation. Never copy server
// connection settings into this descriptor, including for remote metric stores.
func (s *Service) Seed(ctx context.Context, tx *gorm.DB, space string) error {
	var count int64
	if err := tx.Model(&models.Asset{}).Where("workspace_id=? AND code=?", space, BuiltinCode).Count(&count).Error; err != nil || count != 0 {
		return err
	}
	const data = `{"driver":"agentuse"}`
	code := BuiltinCode
	now := s.Now().Unix()
	a := models.Asset{ID: uuid.NewString(), Code: &code, WorkspaceID: space, Kind: "timeseries", Name: "AgentUse", Owner: "system", CreatedAt: now, UpdatedAt: now}
	if err := tx.Create(&a).Error; err != nil {
		return err
	}
	if err := s.Permissions.Replace(workspace.WithID(ctx, space), tx, sdk.User{ID: a.Owner}, permission.Resource{Kind: permission.Asset, ID: a.ID, Owner: a.Owner}, []sdk.AccessGrant{{Subject: sdk.AccessSubject{Kind: permission.Namespace}, Role: permission.Use}}); err != nil {
		return err
	}
	use := models.FileUse{ID: uuid.NewString(), Path: models.AssetContentPath, Filename: "agentuse.json", ContentType: "application/json", CreatedBy: a.Owner, CreatedAt: now}
	return s.Files.PutUse(ctx, tx, assetScope(space, a.ID), &use, strings.NewReader(data), fmt.Sprintf("%x", sha256.Sum256([]byte(data))), int64(len(data)), nil)
}
