package device

import (
	"context"
	"errors"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func validateVisibility(visibility agentuse.DeviceVisibility) error {
	if visibility != agentuse.DeviceVisibilityPrivate && visibility != agentuse.DeviceVisibilityWorkspace {
		return errors.New("visibility must be private or workspace")
	}
	return nil
}

func (s *Service) UpdateVisibility(ctx context.Context, u agentuse.User, id string, visibility agentuse.DeviceVisibility) error {
	if err := validateVisibility(visibility); err != nil {
		return err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := managedDevice(ctx, tx, u, id)
	if err != nil || d.Visibility == visibility {
		return err
	}
	if err := tx.Model(&models.Device{}).Where("id=? AND workspace_id=?", id, d.WorkspaceID).Update("visibility", visibility).Error; err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	// Members need to refresh on both grants and revocations.
	s.Changes.PublishWorkspace(notification.Change{WorkspaceID: d.WorkspaceID, Resource: "devices", ID: id})
	return nil
}

func (s *Service) publishChange(d agentuse.Device) {
	change := notification.Change{WorkspaceID: d.WorkspaceID, Resource: "devices", ID: d.ID}
	if d.Visibility == agentuse.DeviceVisibilityWorkspace {
		s.Changes.PublishWorkspace(change)
		return
	}
	s.Changes.Publish(change, d.UserID)
}
