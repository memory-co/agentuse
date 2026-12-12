package models

// ConversationRunDelegation keeps a manager run linked to the report it requested.
type ConversationRunDelegation struct {
	WorkspaceID          string  `gorm:"size:128;not null;index:delegation_parent,priority:1"`
	ParentConversationID string  `gorm:"size:128;not null;index:delegation_parent,priority:2"`
	ParentRunID          string  `gorm:"size:128;primaryKey"`
	ChildConversationID  string  `gorm:"size:128;primaryKey;index:delegation_round,priority:1"`
	ChildRoundSeq        int64   `gorm:"primaryKey;autoIncrement:false;index:delegation_round,priority:2"`
	ReportMessageID      *string `gorm:"size:128"`
}
