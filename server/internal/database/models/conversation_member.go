package models

type ConversationMember struct {
	WorkspaceID    string `gorm:"size:128;primaryKey;index:conversation_member_user,priority:1"`
	ConversationID string `gorm:"size:128;primaryKey"`
	UserID         string `gorm:"size:128;primaryKey;index:conversation_member_user,priority:2"`
	Role           string `gorm:"size:16;not null;check:conversation_member_role,role IN ('owner','member')"`
	JoinedAt       int64  `gorm:"not null"`
}

func (ConversationMember) TableName() string { return "conversation_member" }
