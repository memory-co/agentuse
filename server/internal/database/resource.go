package database

import (
	"context"
	"errors"
	sdk "github.com/memory-co/agentuse/sdk/golang"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

var ErrResourceConflict = errors.New("resource changed or name already taken, read it again")

type ResourceWrite struct {
	KeepAnnotations                     bool              // editors never receive the owner's last-applied configuration
	Access                              []sdk.AccessGrant // nil preserves grants on an existing resource
	Name, Previous, Labels, Annotations string
}

// Save is part of the same serialized transaction as the domain update.
// Calls from non-declarative operations leave field ownership unchanged.
func (m *ResourceWrite) Save(tx *gorm.DB, ns, resource, id string) error {
	if m == nil {
		return nil
	}
	row := models.ResourceMetadata{Namespace: ns, Resource: resource, Name: m.Name, ResourceID: id, Revision: uuid.NewString(), Labels: models.Text(m.Labels), Annotations: models.Text(m.Annotations)}
	if m.Previous == "" {
		err := tx.Create(&row).Error
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ErrResourceConflict
		}
		return err
	}
	changes := map[string]any{"revision": row.Revision, "labels": row.Labels}
	if !m.KeepAnnotations {
		changes["annotations"] = row.Annotations
	}
	res := tx.Model(&row).Where("revision=? AND resource_id=?", m.Previous, id).Updates(changes)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrResourceConflict
	}
	return nil
}
func (s *DB) ResourceNames(ctx context.Context, resource string, ids []string) (map[string]models.ResourceMetadata, error) {
	ns := workspace.ID(ctx)
	if resource == "namespaces" {
		ns = ""
	}
	result := map[string]models.ResourceMetadata{}
	for len(ids) > 0 {
		n := min(len(ids), 300)
		var rows []models.ResourceMetadata
		if err := s.db.WithContext(ctx).Where("namespace=? AND resource=? AND resource_id IN ?", ns, resource, ids[:n]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.ResourceID] = row
		}
		ids = ids[n:]
	}
	return result, nil
}
func (s *DB) ResourceID(ctx context.Context, resource, name string) (string, error) {
	var row models.ResourceMetadata
	err := s.db.WithContext(ctx).Where("namespace=? AND resource=? AND name=?", workspace.ID(ctx), resource, name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return row.ResourceID, err
}
func ForgetResource(tx *gorm.DB, ns, resource, id string) error {
	return tx.Where("namespace=? AND resource=? AND resource_id=?", ns, resource, id).Delete(&models.ResourceMetadata{}).Error
}
