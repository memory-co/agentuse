package device

import (
	"context"
	"errors"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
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
	query := database.DeviceCols + database.GetDeviceClause + " AND workspace_id=?"
	args := []any{id, workspace.ID(ctx)}
	if !u.IsAdmin() {
		query += database.GetDeviceClause2
		args = append(args, u.ID)
	}
	d, err := database.ScanDevice(database.Row(ctx, tx, query, args...))
	if err != nil || d.Visibility == visibility {
		return err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE devices SET visibility=? WHERE id=? AND workspace_id=?", visibility, id, d.WorkspaceID); err != nil {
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
