package device

import (
	"context"
	"time"

	"github.com/memory-co/agentuse/internal/securews"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/notification"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// Service owns the device business operations. Peers are explicit contracts.
type Service struct {
	Identity *securews.Identity
	DB       *gorm.DB
	Now      func() time.Time
	Changes  *notification.Broker
	Notifier interface {
		Disconnect(string)
		KickUser(string)
	}
	ConversationService conversationService
	Runs                interface {
		AccessForRequestIn(context.Context, *gorm.DB, string) (run.AccessPrincipal, error)
	}
	PortsChanged func(workspaceID, deviceID string)
}

type conversationService interface {
	NotifyDeviceConversations(context.Context, string)
	RetireDeviceMessages(ctx context.Context, tx *gorm.DB, id, reason string) error
}
