package client

import (
	"context"
	"strings"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func (s *Service) DeleteDevice(ctx context.Context, u agentuse.User, id string) error {
	if strings.HasPrefix(id, "self-") {
		return database.ErrResourceConflict
	}
	d := agentuse.Device{ID: id}
	if err := s.deleteDevice(ctx, u, &d); err != nil {
		return err
	}
	s.Notifier.Disconnect(id)
	s.ConversationService.NotifyDeviceConversations(ctx, id)
	s.Notifier.KickUser(d.UserID)
	return nil
}

func (s *Service) ResetDeviceSetup(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	if strings.HasPrefix(id, "self-") {
		return agentuse.Device{}, database.ErrResourceConflict
	}
	d, err := s.resetDeviceSetup(ctx, u, id)
	if err == nil {
		s.Notifier.Disconnect(d.ID)
		s.ConversationService.NotifyDeviceConversations(ctx, d.ID)
	}
	return d, err
}

func (s *Service) SetDeviceHarnessScope(ctx context.Context, u agentuse.User, id, harness, scope string) error {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	changed, err := s.setHarnessScope(ctx, tx, u, id, harness, scope)
	if err != nil {
		return err
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	if changed {
		// Both sharing and revocation change the namespace runtime picker.
		s.Permissions.Publish(ctx, permission.Resource{Kind: permission.Device, ID: id, Owner: u.ID}, namespaceUse())
		if scope == agentuse.HarnessNamespace {
			s.Notifier.KickUser(u.ID)
		}
	}
	return nil
}

func (s *Service) VisibleDevice(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	rows, err := s.VisibleDevices(ctx, u, id, nil)
	if err != nil {
		return agentuse.Device{}, err
	}
	if len(rows) != 1 || id == "" {
		return agentuse.Device{}, database.ErrNotFound
	}
	return rows[0], nil
}
