package models

type ConversationMember struct {
	Namespace      string `gorm:"size:128;primaryKey;index:v2_conversation_member_user,priority:1"`
	ConversationID string `gorm:"size:128;primaryKey"`
	UserID         string `gorm:"size:128;primaryKey;index:v2_conversation_member_user,priority:2"`
	Role           string `gorm:"size:16;not null;check:v2_conversation_member_role,role IN ('owner','member')"`
	JoinedAt       int64  `gorm:"not null"`
}
