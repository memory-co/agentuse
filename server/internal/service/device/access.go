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

// A runtime picker also needs online/offline changes for shared installations
// on private hosts. Change notifications carry only the device ID.
func (s *Service) publishRuntimeChange(d agentuse.Device, previous []agentuse.AccessGrant) {
	ctx := workspace.WithID(context.Background(), d.WorkspaceID)
	var shared int64
	if err := usableHarnesses(ctx, s.DB, "").Where("h.device_id=?", d.ID).Limit(1).Count(&shared).Error; err == nil && shared > 0 {
		s.Permissions.Publish(ctx, deviceResource(d), namespaceUse())
		return
	}
	grants, _ := s.Permissions.Grants(ctx, s.DB, permission.Device, d.ID)
	s.Permissions.Publish(ctx, deviceResource(d), previous, grants)
}
