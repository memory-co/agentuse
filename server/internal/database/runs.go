package database

type Run struct {
	WorkspaceID     string  `gorm:"size:128;not null;default:default;index"`
	AccessTokenHash *string `gorm:"size:64;uniqueIndex:runs_access_token"`
	AccessExpiresAt *int64
	ID              string  `gorm:"size:128;primaryKey;index:runs_conversation,priority:3"`
	ConversationID  string  `gorm:"size:128;not null;index:runs_conversation,priority:1"`
	FirstMessageID  string  `gorm:"size:128;not null"`
	AgentID         string  `gorm:"size:128;not null"`
	AgentVersionID  string  `gorm:"size:128;not null"`
	DeviceID        string  `gorm:"size:128;not null"`
	SessionID       string  `gorm:"size:128;not null"`
	Harness         string  `gorm:"size:128;not null"`
	HarnessRevision Text    `gorm:"not null"`
	Status          string  `gorm:"size:16;not null;default:running"`
	ResultMessageID *string `gorm:"size:128"`
	Output          Text    `gorm:"not null;default:('')"`
	Error           Text    `gorm:"not null;default:('')"`
	Result          *Text
	CreatedAt       int64 `gorm:"autoCreateTime:false;not null;index:runs_conversation,priority:2"`
	UpdatedAt       int64 `gorm:"autoUpdateTime:false;not null"`
}
