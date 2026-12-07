package device

import (
	"context"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func (s *Service) DeleteDevice(ctx context.Context, u agentuse.User, id string) error {
	d := agentuse.Device{ID: id}
	if err := s.deleteDevice(ctx, u, &d); err != nil {
		return err
	}
	s.Notifier.Disconnect(id)
	s.ConversationService.NotifyDeviceConversations(ctx, id)
	s.Notifier.KickUser(d.UserID)
	s.publishChange(d)
	return nil
}

func (s *Service) ResetDeviceSetup(ctx context.Context, u agentuse.User, id string) (agentuse.Device, error) {
	d, err := s.resetDeviceSetup(ctx, u, id)
	if err == nil {
		s.Notifier.Disconnect(d.ID)
		s.ConversationService.NotifyDeviceConversations(ctx, d.ID)
		s.publishChange(d)
	}
	return d, err
}

func (s *Service) SetDeviceHarnessEnabled(ctx context.Context, u agentuse.User, id, harness string, enabled bool) error {
	if err := s.setDeviceHarnessEnabled(ctx, u, id, harness, enabled); err != nil {
		return err
	}
	d, err := s.GetDevice(ctx, u, id)
	if err != nil {
		return err
	}
	s.publishChange(d)
	if enabled {
		s.Notifier.KickUser(d.UserID)
	}
	return nil
}
