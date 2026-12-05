package database

type RunRequest struct {
	WorkspaceID    string `gorm:"size:128;not null;default:default;index"`
	RequestID      string `gorm:"size:128;primaryKey"`
	ConversationID string `gorm:"size:128;not null"`
	RunID          string `gorm:"size:128;not null"`
	SessionID      string `gorm:"size:128;not null"`
	DeviceID       string `gorm:"size:128;not null"`
	Payload        Text   `gorm:"not null"`
	State          string `gorm:"size:16;not null"`
	Answer         *Text
	AnsweredBy     *string `gorm:"size:128"`
	CreatedAt      int64   `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64   `gorm:"autoUpdateTime:false;not null"`
}
