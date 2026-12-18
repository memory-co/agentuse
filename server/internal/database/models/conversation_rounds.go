package models

type ConversationRound struct {
	Namespace       string `gorm:"size:128;not null;default:default;index"`
	ConversationID  string `gorm:"size:128;primaryKey;uniqueIndex:v2_conversation_rounds_active,priority:1"`
	Seq             int64  `gorm:"primaryKey;autoIncrement:false;check:v2_conversation_rounds_seq,seq>0"`
	StartMessageSeq int64  `gorm:"not null;check:v2_conversation_rounds_start,start_message_seq>0"`
	EndMessageSeq   *int64
	CreatedAt       int64  `gorm:"autoCreateTime:false;not null"`
	FinishedAt      *int64 `gorm:"check:v2_conversation_rounds_finish,(end_message_seq IS NULL AND finished_at IS NULL) OR (end_message_seq IS NOT NULL AND end_message_seq>=start_message_seq AND finished_at IS NOT NULL)"`
	// NULL values do not collide in a unique index on any supported database.
	ActiveMarker *int16 `gorm:"type:smallint GENERATED ALWAYS AS (CASE WHEN finished_at IS NULL THEN 1 ELSE NULL END) STORED;->;uniqueIndex:v2_conversation_rounds_active,priority:2"`
}
