package models

// Decision represents one complete harness request, including all questions in the batch.
type Decision struct {
	WorkspaceID     string  `gorm:"size:128;not null;default:default;index"`
	RequestID       string  `gorm:"size:128;primaryKey"`
	ConversationID  string  `gorm:"size:128;not null;index:decisions_conversation"`
	RootID          string  `gorm:"size:128;not null;default:'';index:decisions_root_state,priority:1"`
	AgentID         string  `gorm:"size:128;not null;default:''"`
	Deferred        bool    `gorm:"not null;default:false"`
	ResumeMessageID *string `gorm:"size:128;uniqueIndex:decisions_resume_message"`
	ResumeRunID     *string `gorm:"size:128"`
	AnsweredAt      *int64
	RunID           string `gorm:"size:128;not null;index:decisions_run"`
	SessionID       string `gorm:"size:128;not null"`
	DeviceID        string `gorm:"size:128;not null"`
	Payload         Text   `gorm:"not null"`
	State           string `gorm:"size:16;not null;index:decisions_root_state,priority:2"`
	Answer          *Text
	AnsweredBy      *string `gorm:"size:128"`
	CreatedAt       int64   `gorm:"autoCreateTime:false;not null"`
	UpdatedAt       int64   `gorm:"autoUpdateTime:false;not null"`
}
