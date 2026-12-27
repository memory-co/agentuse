package agentuse

import (
	"encoding/json"
)

// Public conversation objects follow docs/server/conversations.md; times are Unix seconds.

type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email" format:"email"`
	Role      string `json:"role" enum:"admin,user"`
	CreatedAt int64  `json:"created_at"`
}

type CreateUserRequest struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty" required:"true" minLength:"1" maxLength:"191"`
	Email string `json:"email" format:"email" maxLength:"254"`
	Role  string `json:"role,omitempty" enum:"admin,user"`
}

type UserToken struct {
	User  User   `json:"user"`
	Token string `json:"token"`
}

type CreatedUser struct {
	UserToken
	OneTimePassword string `json:"one_time_password"`
	LoginURL        string `json:"login_url"`
}

type Harness struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	OwnerID     string `json:"owner_id,omitempty"`
	CreatedAt   int64  `json:"created_at"`
}

type Agent struct {
	Category         string `json:"category,omitempty" maxLength:"32"`
	Avatar           string `json:"avatar,omitempty" doc:"One emoji or a JPEG thumbnail data URL, at most 128x128 pixels and 12 KiB."`
	AccessInfo       `gorm:"-"`
	WorkspaceID      string         `json:"workspace_id,omitempty"`
	CurrentVersionID string         `json:"current_version_id"`
	Version          int            `json:"version"`
	Manager          *AgentRuntime  `json:"manager,omitempty"`
	Executors        []AgentRuntime `json:"executors,omitempty"`
	Instructions     string         `json:"instructions"`
	Assets           []AssetRef     `json:"assets"`
	ID               string         `json:"id"`
	UserID           string         `json:"user_id"`

	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

type CreateAgentRequest struct {
	Category string        `json:"category,omitempty" maxLength:"32"`
	Access   []AccessGrant `json:"access,omitempty" nullable:"false"`
	ID       string        `json:"id,omitempty"`

	AgentConfig
}

type CreateDeviceRequest struct {
	TargetNodeID string        `json:"target_node_id,omitempty" maxLength:"128" doc:"已有节点的规范化 SN，指定时只允许绑定该节点"`
	Category     string        `json:"category,omitempty" maxLength:"32"`
	Access       []AccessGrant `json:"access,omitempty" nullable:"false"`
	Name         string        `json:"name,omitempty" doc:"设备名称，省略时注册后使用主机名"`
}

// DeviceMetrics is the latest Client sample. Missing measurements are unavailable.
type DeviceMetrics struct {
	SampledAt int64        `json:"sampled_at"`
	Load      *DeviceLoad  `json:"load,omitempty"`
	CPU       *DeviceCPU   `json:"cpu,omitempty"`
	Memory    *DeviceBytes `json:"memory,omitempty"`
	Disk      *DeviceBytes `json:"disk,omitempty"`
}

type DeviceLoad struct {
	One     float64 `json:"one"`
	Five    float64 `json:"five"`
	Fifteen float64 `json:"fifteen"`
}

type DeviceCPU struct {
	UsedCores  float64 `json:"used_cores"`
	TotalCores int     `json:"total_cores"`
}

type DeviceBytes struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type Device struct {
	Category      string `json:"category,omitempty" maxLength:"32"`
	AccessInfo    `gorm:"-"`
	Metrics       *DeviceMetrics `json:"metrics,omitempty"`
	SN            string         `json:"sn" doc:"Last valid machine serial, or container:<device UID> for a containerized Client."`
	Hostname      string         `json:"hostname" doc:"Hostname reported by the client, independent of the device name."`
	LocalIP       []string       `json:"local_ip" nullable:"false" doc:"Local interface addresses at client startup."`
	PublicIPv4    string         `json:"public_ipv4" doc:"Outbound IPv4 observed at client startup. Empty if unavailable."`
	PublicIPv6    string         `json:"public_ipv6" doc:"Outbound IPv6 observed at client startup. Empty if unavailable."`
	WorkspaceID   string         `json:"workspace_id,omitempty"`
	ClientVersion string         `json:"client_version,omitempty"`
	ClientUpgrade *ClientUpgrade `json:"client_upgrade,omitempty"`
	Capabilities  []string       `json:"capabilities"`
	ID            string         `json:"id"`
	UserID        string         `json:"user_id"`
	Name          string         `json:"name"`

	Status         string          `json:"status" enum:"pending,online,offline"`
	LastSeenAt     *int64          `json:"last_seen_at"`
	CreatedAt      int64           `json:"created_at"`
	Harnesses      []DeviceHarness `json:"harnesses"`
	SetupToken     string          `json:"setup_token,omitempty" doc:"OpenSSH private key body returned by device creation and reset."`
	SetupNodeSN    string          `json:"-"` // Scoped override for a verified cloud registration target.
	SetupServerPin string          `json:"setup_server_pin,omitempty" doc:"Server CA fingerprint returned with the registration command."`
	SetupCommand   string          `json:"setup_command,omitempty" doc:"Registration command containing the device key, returned by creation and reset."`
}

type ClientUpgrade struct {
	TargetVersion string `json:"target_version"`
	Status        string `json:"status" enum:"downloading,restarting,succeeded,failed"`
	Error         string `json:"error,omitempty"`
}

type ClientRelease struct {
	Version string `json:"version"`
}

const (
	HarnessPrivate   = "private"
	HarnessNamespace = "namespace"
)

// RuntimeDevice intentionally omits device inventory, credentials and telemetry.
type RuntimeDevice struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	UserID    string           `json:"user_id"`
	Status    string           `json:"status" enum:"pending,online,offline"`
	Harnesses []RuntimeHarness `json:"harnesses" nullable:"false"`
}

// RuntimeModels is a device-local suggestion list. Custom model IDs are valid too.
type RuntimeModels struct {
	Models       []RuntimeModel `json:"models" nullable:"false"`
	DefaultModel *string        `json:"default_model" nullable:"true"`
}

type RuntimeModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type RuntimeHarness struct {
	RuntimeModels
	Harness   string `json:"harness"`
	Available bool   `json:"available"`
	Scope     string `json:"scope" enum:"private,namespace"`
}

// HarnessUsage is the latest account quota snapshot, independent of run token counts.
type HarnessUsage struct {
	Limits []HarnessLimit `json:"limits" nullable:"false" maxItems:"128"`
}

type HarnessLimit struct {
	Group            string   `json:"group,omitempty" maxLength:"256"`
	Name             string   `json:"name" maxLength:"256"`
	RemainingPercent *float64 `json:"remaining_percent" nullable:"false" minimum:"0" maximum:"100"`
	ResetsAt         string   `json:"resets_at,omitempty" format:"date-time"`
}

type DeviceHarness struct {
	Usage           *HarnessUsage `json:"usage,omitempty"`
	UsageUpdatedAt  int64         `json:"usage_updated_at,omitempty" doc:"上次成功读取账号额度的 Unix 时间（秒）"`
	HarnessRevision string        `json:"harness_revision"`
	Capabilities    []string      `json:"capabilities" nullable:"false"`
	DeviceID        string        `json:"device_id"`
	UserID          string        `json:"user_id"`
	Harness         string        `json:"harness"`
	Version         string        `json:"version"`
	Available       bool          `json:"available"`
	Scope           string        `json:"scope" enum:"private,namespace"`
	UpdatedAt       int64         `json:"updated_at"`
}

const (
	ConversationModeSingle        = "single"
	ConversationModeCollaborative = "collaborative"
)

type Conversation struct {
	ChannelID            string `json:"channel_id,omitempty"`
	ExternalChatID       string `json:"external_chat_id,omitempty"`
	ExternalChatName     string `json:"external_chat_name,omitempty"`
	ExternalChatType     string `json:"external_chat_type,omitempty"`
	WorkspaceID          string `json:"workspace_id,omitempty"`
	Mode                 string `json:"mode" enum:"single,collaborative"`
	ID                   string `json:"id"`
	UserID               string `json:"user_id"`    // 会话创建者
	CreatedBy            string `json:"created_by"` // 发起人
	ParentConversationID string `json:"parent_conversation_id,omitempty"`
	ParentAgentID        string `json:"parent_agent_id,omitempty"`
	Title                string `json:"title"`
	Status               string `json:"status" enum:"idle,pending,running,waiting,resolved"`
	ItemID               int64  `json:"item_id,omitempty"`
	ItemStatus           string `json:"item_status,omitempty" enum:"open,closed"`
	CreatedAt            int64  `json:"created_at"`
	UpdatedAt            int64  `json:"updated_at"`
}

type Message struct {
	ExternalMessageID    string                  `json:"external_message_id,omitempty"`
	ExternalSenderID     string                  `json:"external_sender_id,omitempty"`
	ExternalSenderName   string                  `json:"external_sender_name,omitempty"`
	ExternalCreatedAt    int64                   `json:"external_created_at,omitempty"`
	Source               string                  `json:"source,omitempty" enum:"text,voice,voice_task,channel"`
	VoiceCallID          string                  `json:"voice_call_id,omitempty"`
	VoiceItemID          string                  `json:"voice_item_id,omitempty"`
	WorkspaceID          string                  `json:"workspace_id,omitempty"`
	AgentErrors          map[string]MessageError `json:"agent_errors,omitempty"`
	AuthorConversationID string                  `json:"author_conversation_id,omitempty"`
	AuthorRoundSeq       int64                   `json:"author_round_seq,omitempty"`
	AuthorAgentID        string                  `json:"author_agent_id,omitempty"`
	AuthorName           string                  `json:"author_name,omitempty"`
	AuthorRole           string                  `json:"author_role" enum:"user,agent,child_conversation,external"`
	Attachments          []Attachment            `json:"attachments" nullable:"false"`
	AuthorUserID         string                  `json:"author_user_id,omitempty"`
	ReplyToMessageID     string                  `json:"reply_to_message_id,omitempty"`
	AuthorAgentVersionID string                  `json:"author_agent_version_id,omitempty"`
	Seq                  int64                   `json:"seq"`
	ToAgentIDs           []string                `json:"to_agent_ids" nullable:"false"`
	ToUserIDs            []string                `json:"to_user_ids" nullable:"false"`
	ID                   string                  `json:"id"`
	ConversationID       string                  `json:"conversation_id"`
	Content              string                  `json:"content"`
	CreatedAt            int64                   `json:"created_at"`
}

// MessageError is a negative Client receipt before acceptance, not a run status.
type MessageError struct {
	Error     string `json:"error"`
	Uncertain bool   `json:"uncertain,omitempty"`
}

type ConversationEvent struct {
	AgentVersionID string          `json:"agent_version_id"`
	ID             int64           `json:"id"`
	ConversationID string          `json:"conversation_id"`
	SessionID      string          `json:"session_id"`
	RunID          string          `json:"run_id,omitempty"`
	AgentID        string          `json:"agent_id"`
	DeviceID       string          `json:"device_id"`
	EventSeq       int64           `json:"event_seq"`
	Kind           string          `json:"kind"`
	Payload        json.RawMessage `json:"payload"`
	CreatedAt      int64           `json:"created_at"`
}

// MessageRequest sends text, selected files and an optional reply reference to explicit recipients.
type MessageRequest struct {
	CreateItem       bool     `json:"create_item,omitempty" doc:"明确授权唯一收件智能体在本次运行中创建条目并绑定当前未关联的会话"`
	ReplyToMessageID string   `json:"reply_to_message_id,omitempty" doc:"回复同一 conversation 中已有的消息"`
	AttachmentIDs    []string `json:"attachment_ids,omitempty" maxItems:"64" doc:"本条消息选定的同会话附件 ID；省略或空数组表示没有附件"`
	ToAgentIDs       []string `json:"to_agent_ids,omitempty" doc:"处理本条消息的 Agent ID；仅这些收件人创建执行关系"`
	ToUserIDs        []string `json:"to_user_ids,omitempty" doc:"已有会话读取权限的用户 ID；不改变会话可见性"`
	Prompt           string   `json:"prompt,omitempty" doc:"消息文本；两组收件人均省略时只保存备注"`
}

type ConversationExecutor struct {
	Number                 int    `json:"number"`
	DeviceName             string `json:"device_name"`
	Harness                string `json:"harness"`
	Model                  string `json:"model,omitempty"`
	Available              bool   `json:"available"`
	Completed              int64  `json:"completed"`
	Failed                 int64  `json:"failed"`
	AverageDurationSeconds int64  `json:"average_duration_seconds"`
}

type CreateConversationRequest struct {
	Executor             int      `json:"executor,omitempty" doc:"创建子会话时填写当前智能体版本中的执行者编号，从 1 开始"`
	Mode                 string   `json:"mode,omitempty" enum:"single,collaborative" doc:"single（默认）自己执行；collaborative 协调子对话。子对话只能为 single"`
	ParentConversationID string   `json:"parent_conversation_id,omitempty" doc:"仅已校验的顶层 Agent 可创建执行子对话；parent_agent_id 由来源自动确定"`
	Title                string   `json:"title,omitempty"`
	ToAgentIDs           []string `json:"to_agent_ids,omitempty" doc:"处理首条消息的 Agent ID；省略为空数组，重复 ID 去重"`
	ToUserIDs            []string `json:"to_user_ids,omitempty" doc:"已有会话读取权限的用户 ID；不触发执行"`
	Prompt               string   `json:"prompt,omitempty" doc:"首条消息文本；省略时创建空会话"`
}

type CreateConversationResponse struct {
	Round        *ConversationRound `json:"round,omitempty"`
	Runs         []Run              `json:"runs" nullable:"false"`
	RunInputs    []RunInput         `json:"run_inputs" nullable:"false"`
	Conversation Conversation       `json:"conversation"`
	Message      *Message           `json:"message,omitempty"`
}

// ConversationRound is a conversation-local execution interval, not a run or task.
type ConversationRound struct {
	ConversationID      string `json:"conversation_id"`
	Seq                 int64  `json:"seq"`
	StartMessageSeq     int64  `json:"start_message_seq"`
	EndMessageSeq       *int64 `json:"end_message_seq,omitempty"`
	CreatedAt           int64  `json:"created_at"`
	FinishedAt          *int64 `json:"finished_at,omitempty"`
	ParentDelivery      string `json:"parent_delivery,omitempty" enum:"pending,delivered,failed"`
	ParentMessageID     string `json:"parent_message_id,omitempty"`
	ParentDeliveryError string `json:"parent_delivery_error,omitempty"`
}

const MaxCoordinationPlanBytes = 64 << 10

type CoordinationPlan struct {
	AgentID   string `json:"agent_id"`
	AgentName string `json:"agent_name"`
	Markdown  string `json:"markdown"`
}

type SetCoordinationPlanRequest struct {
	Markdown *string `json:"markdown" nullable:"false"`
}

type ConversationDetail struct {
	Rounds           []ConversationRound `json:"rounds" nullable:"false"`
	Runs             []Run               `json:"runs" nullable:"false"`
	RunInputs        []RunInput          `json:"run_inputs" nullable:"false"`
	RunCounts        map[string]int      `json:"run_counts"`
	Conversation     Conversation        `json:"conversation"`
	Messages         []Message           `json:"messages" nullable:"false"`
	PendingDecisions []Question          `json:"pending_decisions,omitempty" doc:"Open native requests, including direct children in a root summary."`
	Questions        []Question          `json:"questions" nullable:"false"`
	Events           []ConversationEvent `json:"events" nullable:"false"`
}

// Question preserves the public harnessctl request snapshot. Use ReplyRunRequest.
type Question struct {
	Deferred        bool            `json:"deferred,omitempty" doc:"Answer starts a new run in the original session."`
	ResumeMessageID *string         `json:"resume_message_id,omitempty"`
	ResumeRunID     *string         `json:"resume_run_id,omitempty"`
	AgentID         string          `json:"agent_id,omitempty"`
	AnsweredAt      *int64          `json:"answered_at,omitempty"`
	DeliveryError   string          `json:"delivery_error,omitempty"`
	RequestID       string          `json:"request_id"`
	ConversationID  string          `json:"conversation_id"`
	RunID           string          `json:"run_id"`
	State           string          `json:"state" enum:"pending,submitting,replied,expired,cancelled"`
	Payload         json.RawMessage `json:"payload"`
	Answer          json.RawMessage `json:"answer,omitempty"`
	AnsweredBy      string          `json:"answered_by,omitempty"`
	CreatedAt       int64           `json:"created_at"`
}

// Reply contains the saved message. Execution facts arrive through Client accepted events.
type Reply struct {
	Round     *ConversationRound `json:"round,omitempty"`
	Runs      []Run              `json:"runs"`
	RunInputs []RunInput         `json:"run_inputs" nullable:"false"`
	Message   *Message           `json:"message"`
}

// ConversationSource identifies an existing Client execution; Server verifies it.
// It is not a credential and never creates a second run or session identity.
type ConversationSource struct {
	ConversationID string `json:"conversation_id"`
	AgentID        string `json:"agent_id"`
	SessionID      string `json:"session_id"`
	RunID          string `json:"run_id"`
}

func (u User) IsAdmin() bool { return u.Role == "admin" }

// Public identity, conversation and device states used by the Server and clients.
const (
	RoleAdmin                = "admin"
	RoleUser                 = "user"
	RoleUserMsg              = "user"
	RoleAgentMsg             = "agent"
	RoleExternalMsg          = "external"
	RoleChildConversationMsg = "child_conversation"
	DevicePending            = "pending"
	DeviceOnline             = "online"
	DeviceOffline            = "offline"
	ConversationIdle         = "idle"
	ConversationPending      = "pending"
	ConversationRunning      = "running"
	ConversationWaiting      = "waiting"
	ConversationResolved     = "resolved"
)
