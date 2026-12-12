package conversation

import (
	"context"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
	fileservice "github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/inbox"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// Service owns the conversation business operations. Peers are explicit contracts.
type Service struct {
	Permissions    *permission.Service
	InboxService   *inbox.Service
	AccessSigner   *access.Signer
	PrepareTimeout time.Duration
	AccessTimeout  time.Duration
	DB             *gorm.DB
	Database       *database.DB
	Now            func() time.Time
	Log            *log.Logger
	Changes        *notification.Broker
	Notifier       interface{ KickAll() }
	IssueLifecycle issueLifecycle
	RunService     runService
	UserService    interface {
		BrowserWorkspacePrincipal(context.Context, *gorm.DB, string) (string, string, error)
	}
	AgentService interface {
		ReadVersion(context.Context, *gorm.DB, string) (agentuse.AgentVersion, error)
	}
	DeviceService interface {
		CheckRuntime(ctx context.Context, q *gorm.DB, ownerID, deviceID, harness string) error
	}
	AssetReferences interface {
		ReferencesAttachment(context.Context, *gorm.DB, string, string) (bool, error)
		RemoveConversationAssets(context.Context, *gorm.DB, string) error
	}
	Files                        *fileservice.Service
	conversationAttachmentLimits conversationAttachmentLimits
}

type runService interface {
	AccessForRequestIn(context.Context, *gorm.DB, string) (access.Principal, error)
	AddFileOutput(ctx context.Context, tx *gorm.DB, runID, fileUseID string) error
	ApplyClientEvent(ctx context.Context, device string, envelope protocol.ClientEvent, consumer run.ExecutionEventConsumer) error
	DeleteConversationExecution(ctx context.Context, tx *gorm.DB, id string) error
	DispatchedTarget(ctx context.Context, q *gorm.DB, device, conversation, message, agent string) (run.MessageTarget, error)
	RunInputsIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.RunInput, error)
	InputsForRun(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.RunInput, error)
	SnapshotEvents(ctx context.Context, tx *gorm.DB, conversation string, runIDs []string) (func() ([]agentuse.ConversationEvent, error), error)
	LinkRunReply(ctx context.Context, tx *gorm.DB, run, message string) error
	PendingDecisions(context.Context, *gorm.DB, string) ([]agentuse.Question, error)
	QuestionsIn(ctx context.Context, q *gorm.DB, conversation, runID string) ([]agentuse.Question, error)
	RemoveFileOutput(ctx context.Context, tx *gorm.DB, fileUseID string) error
	RunsIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.Run, error)
	RunSummariesIn(ctx context.Context, q *gorm.DB, conversation string) ([]agentuse.Run, error)
	RunIn(ctx context.Context, q *gorm.DB, conversation, id string) (agentuse.Run, error)
}

type issueLifecycle interface {
	IsCommentDelivery(context.Context, *gorm.DB, string, string, string) (bool, error)
	RecordConversationActivity(context.Context, *gorm.DB, agentuse.Message) error
	DeleteConversation(context.Context, agentuse.User, string, bool) error
	SetConversationClosed(context.Context, agentuse.User, string, bool) (agentuse.Conversation, bool, error)
}
