package models

// ConversationAgentBinding freezes a session's Agent version and runtime.
type ConversationAgentBinding struct {
	WorkspaceID      string `gorm:"size:128;not null"`
	ConversationID   string `gorm:"size:128;primaryKey"`
	AgentID          string `gorm:"size:128;primaryKey"`
	AgentVersionID   string `gorm:"size:128;not null"`
	Executor         int    `gorm:"not null"` // 0 is the manager, positive numbers select a versioned executor.
	DeviceID         string `gorm:"size:128;not null"`
	Harness          string `gorm:"size:128;not null"`
	Model            Text   `gorm:"not null"`
	CoordinationPlan Text   // Latest shared Markdown plan for a root manager only.
}
