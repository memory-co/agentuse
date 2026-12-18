package models

type IssueUpdateMessage struct {
	Namespace string `gorm:"size:128;not null;default:default;index"`
	UpdateID  string `gorm:"primaryKey;size:128"`
	MessageID string `gorm:"primaryKey;size:128"`
	Position  int    `gorm:"not null"`
}
