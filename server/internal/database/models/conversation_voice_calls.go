package models

// ConversationVoiceCall keeps only routing and replay metadata. Media and
// transcripts never enter this table. A call can produce several inputs.
type ConversationVoiceCall struct {
	ID             string `gorm:"size:36;primaryKey"`
	Namespace      string `gorm:"size:128;not null"`
	ConversationID string `gorm:"size:128;not null;index"`
	UserID         string `gorm:"size:128;not null"`
	DeviceID       string `gorm:"size:128;not null"`
	PublicKeyHash  string `gorm:"size:64;not null"`
	SourceRunID    string `gorm:"size:128;not null"`
	Messages       JSON   `gorm:"not null"` // native input ID -> saved message ID
}
