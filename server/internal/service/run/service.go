package run

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/decision"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

// Service owns the run business operations. Peers are explicit contracts.
type Service struct {
	Decisions      *decision.Service
	Files          *file.Service
	ArchiveWake    chan struct{}
	AccessSigner   *access.Signer
	PrepareTimeout time.Duration
	AccessTimeout  time.Duration
	DB             *gorm.DB
	Database       *database.DB
	Now            func() time.Time
	Notifier       interface {
		PushRun(string, protocol.Message)
	}
	AgentService        agentService
	ConversationService conversationService
	Assets              *asset.Service
}

type agentService interface {
	ReadVersion(ctx context.Context, q *gorm.DB, id string) (agentuse.AgentVersion, error)
}

type conversationService interface {
	ResumeDecision(context.Context, *gorm.DB, agentuse.User, agentuse.Run, string) (string, error)
	MessageCommitted(context.Context, string)
	NotifyConversation(context.Context, string)
	GetConversation(ctx context.Context, u agentuse.User, id string) (agentuse.Conversation, error)
	DeliveryChanged(ctx context.Context, conversation string)
	PrepareMessage(ctx context.Context, tx *gorm.DB, p MessageTarget) (protocol.ConversationMessage, error)
	SaveMessageDispatch(context.Context, *gorm.DB, string, string, protocol.ConversationMessage) error
	SaveMessageError(context.Context, *gorm.DB, string, string, *agentuse.MessageError) error
	ProjectStatus(ctx context.Context, tx *gorm.DB, conversation string, now int64) error
}
