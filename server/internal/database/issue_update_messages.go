package database

type IssueUpdateMessage struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	UpdateID    string `gorm:"primaryKey;size:128"`
	MessageID   string `gorm:"primaryKey;size:128"`
	Position    int    `gorm:"not null"`
}
