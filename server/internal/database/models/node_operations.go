package models

// NodeOperation is both the job and its audit record. Keep terminal rows.
// Each new action (including expiry or cleanup) gets its own operation.
// Retries reuse the original operation and must match its request hash.
type NodeOperation struct {
	ID                 string  `gorm:"size:128;primaryKey"`
	WorkspaceID        string  `gorm:"size:128;not null;uniqueIndex:node_operation_request;index:node_history,priority:1;index:ingress_history,priority:1"`
	IdempotencyKey     string  `gorm:"size:191;not null;uniqueIndex:node_operation_request"`
	RequestHash        string  `gorm:"size:64;not null"`
	NodeID             string  `gorm:"size:128;not null;index;index:node_history,priority:2"`
	IngressID          *string `gorm:"size:128;index;index:ingress_history,priority:2"`
	Action             string  `gorm:"size:32;not null"`
	Generation         int64   `gorm:"not null"`
	RuntimeRevision    int64   `gorm:"not null"`
	ActivationRevision *int64
	// Preserve the original caller and redacted target across retries.
	OperationActor `gorm:"embedded"`
	Snapshot       *JSON
	// Append transitions atomically with status changes, never heartbeats.
	History       *JSON
	Status        string `gorm:"size:32;not null;index:node_operation_due"`
	NextAttemptAt *int64 `gorm:"index:node_operation_due"`
	Attempts      int    `gorm:"not null"`
	LeaseOwner    string `gorm:"size:128"`
	LeaseUntil    *int64
	// Immutable target for retrying cleanup after a revision changes.
	CleanupTarget *JSON
	LastError     Text
	CreatedAt     int64 `gorm:"index:node_history,priority:3;index:ingress_history,priority:3"`
	UpdatedAt     int64
	FinishedAt    *int64
}

// OperationActor separates the caller's conversation from the target's
// origin so a coordinator can close a route opened by a child Run.
type OperationActor struct {
	ActorType            string `gorm:"size:16;not null;default:unknown"`
	UserID               string `gorm:"size:128"`
	AgentID              string `gorm:"size:128"`
	RunID                string `gorm:"size:128;index"`
	ActorNodeID          string `gorm:"size:128"`
	ActorConversationID  string `gorm:"size:128"`
	ConversationID       string `gorm:"size:128;index"`
	ParentConversationID string `gorm:"size:128;index"`
}
