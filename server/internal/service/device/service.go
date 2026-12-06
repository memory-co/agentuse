package device

import (
	"context"
	"github.com/memory-co/agentuse/internal/securews"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/notification"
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
}

type conversationService interface {
	NotifyDeviceConversations(context.Context, string)
	RetireDeviceMessages(ctx context.Context, tx *gorm.DB, id, reason string) error
}
