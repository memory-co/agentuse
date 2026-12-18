package models

// ConversationRunDelegation keeps a manager run linked to the report it requested.
type ConversationRunDelegation struct {
	Namespace            string  `gorm:"size:128;not null;index:v2_delegation_parent,priority:1"`
	ParentConversationID string  `gorm:"size:128;not null;index:v2_delegation_parent,priority:2"`
	ParentRunID          string  `gorm:"size:128;primaryKey"`
	ChildConversationID  string  `gorm:"size:128;primaryKey;index:v2_delegation_round,priority:1"`
	ChildRoundSeq        int64   `gorm:"primaryKey;autoIncrement:false;index:v2_delegation_round,priority:2"`
	ReportMessageID      *string `gorm:"size:128"`
}
