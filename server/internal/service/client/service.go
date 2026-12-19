package client

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// Service owns Client registrations, authentication and connections. Peers are explicit contracts.
type Service struct {
	Permissions *permission.Service
	Identity    *securews.Identity
	DB          *gorm.DB
	Now         func() time.Time
	Notifier    interface {
		Disconnect(string)
		KickUser(string)
	}
	ConversationService conversationService
	Runs                interface {
		AccessForRequestIn(context.Context, *gorm.DB, string) (access.Principal, error)
	}
	PortsChanged func(workspaceID, deviceID string)
}

type conversationService interface {
	NotifyDeviceConversations(context.Context, string)
	RetireDeviceMessages(ctx context.Context, tx *gorm.DB, id, reason string) error
}
