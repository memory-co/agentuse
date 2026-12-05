package models

type IssueNumber struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	IssueID     int64  `gorm:"primaryKey;autoIncrement:false"`
}
