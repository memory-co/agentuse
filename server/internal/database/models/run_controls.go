package models

type RunControl struct {
	Namespace      string `gorm:"size:128;not null;default:default;index"`
	Seq            int64  `gorm:"primaryKey;autoIncrement"`
	ID             string `gorm:"size:128;not null;uniqueIndex:v2_run_controls_id"`
	ConversationID string `gorm:"size:128;not null"`
	SessionID      string `gorm:"size:128;not null"`
	RunID          string `gorm:"size:128;not null"`
	DeviceID       string `gorm:"size:128;not null"`
	Kind           string `gorm:"size:32;not null"`
	RequestID      string `gorm:"size:128;not null;default:''"`
	Answer         *Text
	State          string `gorm:"size:16;not null;default:pending"`
	Error          Text   `gorm:"not null;default:('')"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}
