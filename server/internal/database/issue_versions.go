package database

type IssueVersion struct {
	WorkspaceID   string `gorm:"size:128;not null;default:default;index"`
	IssueID       int64  `gorm:"primaryKey;autoIncrement:false"`
	Version       int64  `gorm:"primaryKey;autoIncrement:false"`
	Body          Text   `gorm:"not null"`
	AuthorUserID  string `gorm:"size:128;not null"`
	AuthorAgentID string `gorm:"size:128;not null"`
	MessageIDs    Text   `gorm:"not null"`
	CreatedAt     int64  `gorm:"autoCreateTime:false;not null"`
}
