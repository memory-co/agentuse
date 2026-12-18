package models

// NodeOperation persists work against a node or one of its ingress routes.
// Retries reuse the original operation and must match its request hash.
type NodeOperation struct {
	ID                 string  `gorm:"size:128;primaryKey"`
	WorkspaceID        string  `gorm:"size:128;not null;uniqueIndex:node_operation_request"`
	IdempotencyKey     string  `gorm:"size:191;not null;uniqueIndex:node_operation_request"`
	RequestHash        string  `gorm:"size:64;not null"`
	NodeID             string  `gorm:"size:128;not null;index"`
	IngressID          *string `gorm:"size:128;index"`
	Action             string  `gorm:"size:32;not null"`
	Generation         int64   `gorm:"not null"`
	RuntimeRevision    int64   `gorm:"not null"`
	ActivationRevision *int64
	Status             string `gorm:"size:32;not null;index:node_operation_due"`
	NextAttemptAt      *int64 `gorm:"index:node_operation_due"`
	Attempts           int    `gorm:"not null"`
	LeaseOwner         string `gorm:"size:128"`
	LeaseUntil         *int64
	LastError          Text
	CreatedAt          int64
	UpdatedAt          int64
	FinishedAt         *int64
}

// OperationActor separates the caller's conversation from the target's
// origin so a coordinator can close a route opened by a child Run.
type OperationActor struct {
	ActorType            string `gorm:"size:16;not null"`
	UserID               string `gorm:"size:128"`
	AgentID              string `gorm:"size:128"`
	RunID                string `gorm:"size:128;index"`
	ActorNodeID          string `gorm:"size:128"`
	ActorConversationID  string `gorm:"size:128"`
	ConversationID       string `gorm:"size:128;index"`
	ParentConversationID string `gorm:"size:128;index"`
}

type NodeEvent struct {
	ID              int64   `gorm:"primaryKey;autoIncrement;index:node_events_history,priority:3"`
	WorkspaceID     string  `gorm:"size:128;not null;index:node_events_history,priority:1"`
	NodeID          string  `gorm:"size:128;not null;index:node_events_history,priority:2"`
	OperationID     *string `gorm:"size:128;index"`
	RuntimeRevision int64
	Action          string `gorm:"size:32;not null"`
	OperationActor  `gorm:"embedded"`
	Outcome         string `gorm:"size:32;not null"`
	Reason          Text
	CreatedAt       int64
}
