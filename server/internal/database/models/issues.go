package models

type Issue struct {
	Namespace      string `gorm:"size:128;not null;index:v2_issues_namespace"`
	IssueID        int64  `gorm:"primaryKey;autoIncrement:false"`
	ConversationID string `gorm:"size:128;uniqueIndex:v2_issues_conversation_unique"`
	Title          Text   `gorm:"not null"`
	Owner          string `gorm:"size:128;not null"`
	Status         string `gorm:"size:16;not null"`
	Version        int64  `gorm:"not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	DeletedAt      *int64
	UpdatedAt      int64 `gorm:"autoUpdateTime:false;not null"`
}
