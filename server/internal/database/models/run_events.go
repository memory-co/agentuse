package models

type RunEvent struct {
	Namespace      string `gorm:"size:128;not null;default:default;index"`
	ID             int64  `gorm:"primaryKey;autoIncrement"`
	ConversationID string `gorm:"size:128;not null"`
	SessionID      string `gorm:"size:128;not null;uniqueIndex:v2_run_events_source,priority:2"`
	RunID          string `gorm:"size:128;not null;default:''"`
	AgentID        string `gorm:"size:128;not null"`
	AgentVersionID string `gorm:"size:128;not null"`
	DeviceID       string `gorm:"size:128;not null;uniqueIndex:v2_run_events_source,priority:1"`
	EventSeq       int64  `gorm:"not null;uniqueIndex:v2_run_events_source,priority:3"`
	MessageID      string `gorm:"size:128;not null;default:''"`
	Kind           string `gorm:"size:32;not null"`
	Payload        Text   `gorm:"not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
}
