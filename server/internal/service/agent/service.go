package agent

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// Service owns the agent business operations. Peers are explicit contracts.
type Service struct {
	Permissions         *permission.Service
	DB                  *gorm.DB
	Now                 func() time.Time
	ConversationService interface{ ParentAgentDeleted(context.Context, string) }
	DeviceService       deviceService
	Assets              *asset.Service
}

type deviceService interface {
	CheckRuntime(ctx context.Context, q *gorm.DB, ownerID, deviceID, harness string) error
}
