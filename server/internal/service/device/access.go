package device

import (
	"context"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func (s *Service) publishChange(d agentuse.Device) {
	ctx := workspace.WithID(context.Background(), d.WorkspaceID)
	grants, _ := s.Permissions.Grants(ctx, s.DB, permission.Device, d.ID)
	s.Permissions.Publish(ctx, deviceResource(d), grants)
}

func deviceResource(d agentuse.Device) permission.Resource {
	return permission.Resource{Kind: permission.Device, ID: d.ID, Owner: d.UserID}
}
