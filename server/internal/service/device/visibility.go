package device

import (
	"context"
	"errors"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/permission"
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
	return s.Permissions.SetNamespace(ctx, u, permission.Device, id, visibility == agentuse.DeviceVisibilityWorkspace)
}

func (s *Service) publishChange(d agentuse.Device) {
	ctx := workspace.WithID(context.Background(), d.WorkspaceID)
	grants, _ := s.Permissions.Grants(ctx, s.DB, permission.Device, d.ID)
	s.Permissions.Publish(ctx, deviceResource(d), grants)
}

func deviceResource(d agentuse.Device) permission.Resource {
	return permission.Resource{Kind: permission.Device, ID: d.ID, Owner: d.UserID}
}
