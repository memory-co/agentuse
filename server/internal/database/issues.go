package database

type Issue struct {
	WorkspaceID    string `gorm:"size:128;not null;index:issues_workspace"`
	IssueID        int64  `gorm:"primaryKey;autoIncrement:false"`
	ConversationID string `gorm:"size:128;uniqueIndex:issues_conversation_unique"`
	Title          Text   `gorm:"not null"`
	Owner          string `gorm:"size:128;not null"`
	ParentIssueID  *int64 `gorm:"index:issues_parent_v4"`
	Status         string `gorm:"size:16;not null"`
	Version        int64  `gorm:"not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}
