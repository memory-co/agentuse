package client

import (
	"context"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

// Service owns Client registrations, authentication and connections. Peers are explicit contracts.
type Service struct {
	Nodes interface {
		RegisterClient(tx *gorm.DB, pending models.NodePending, sn, hostname string, container bool, now int64) error
		ClearClient(tx *gorm.DB, d agentuse.Device) error
		ReportClient(tx *gorm.DB, d agentuse.Device, now int64, connect bool) error
		TouchClient(tx *gorm.DB, ns, id string, metrics *agentuse.DeviceMetrics, now int64) error
		DisconnectClient(tx *gorm.DB, id string, now int64) error
		MarkClientsOffline(tx *gorm.DB) error
		RenameClient(tx *gorm.DB, ns, id, name string) error
	}
	Permissions *permission.Service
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
