package models

type IssueUpdate struct {
	Namespace             string  `gorm:"size:128;not null;default:default;index"`
	UpdateID              string  `gorm:"primaryKey;size:128"`
	IssueID               int64   `gorm:"not null;uniqueIndex:v2_issue_update_order,priority:1"`
	Seq                   int64   `gorm:"not null;uniqueIndex:v2_issue_update_order,priority:2"`
	Kind                  string  `gorm:"size:16;not null;default:update"`
	ConversationMessageID *string `gorm:"size:128;uniqueIndex"`
	Summary               Text    `gorm:"not null"`
	PublishedBy           string  `gorm:"size:128;not null"`
	UpdatedBy             string  `gorm:"size:128;not null"`
	PublishedAt           int64   `gorm:"not null"`
	UpdatedAt             int64   `gorm:"autoUpdateTime:false;not null"`
}
