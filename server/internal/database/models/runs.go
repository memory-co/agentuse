package models

type Run struct {
	Namespace       string  `gorm:"size:128;not null;default:default;index;index:v2_runs_agent_recent,priority:1"`
	AccessTokenHash *string `gorm:"size:64;uniqueIndex:v2_runs_access_token"`
	AccessExpiresAt *int64
	ID              string  `gorm:"size:128;primaryKey;index:v2_runs_conversation,priority:3;index:v2_runs_agent_recent,priority:4"`
	ConversationID  string  `gorm:"size:128;not null;index:v2_runs_conversation,priority:1"`
	FirstMessageID  string  `gorm:"size:128;not null"`
	AgentID         string  `gorm:"size:128;not null;index:v2_runs_agent_recent,priority:2"`
	AgentVersionID  string  `gorm:"size:128;not null"`
	DeviceID        string  `gorm:"size:128;not null;index:v2_runs_event_source,priority:1"`
	SessionID       string  `gorm:"size:128;not null;index:v2_runs_event_source,priority:2"`
	EventArchiveID  *string `gorm:"size:128;index:v2_runs_archive_pending,priority:1"`
	EventMinSeq     int64   `gorm:"not null;default:0"`
	EventMaxSeq     int64   `gorm:"not null;default:0;index:v2_runs_event_source,priority:3"`
	Harness         string  `gorm:"size:128;not null"`
	HarnessRevision Text    `gorm:"not null"`
	Status          string  `gorm:"size:16;not null;default:running;index:v2_runs_archive_pending,priority:2"`
	ResultMessageID *string `gorm:"size:128"`
	Output          Text    `gorm:"not null;default:('')"`
	Error           Text    `gorm:"not null;default:('')"`
	Result          *Text
	CreatedAt       int64 `gorm:"autoCreateTime:false;not null;index:v2_runs_conversation,priority:2;index:v2_runs_agent_recent,priority:3"`
	UpdatedAt       int64 `gorm:"autoUpdateTime:false;not null"`
}
