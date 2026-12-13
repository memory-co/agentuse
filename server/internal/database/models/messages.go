package models

type Message struct {
	Source               string  `gorm:"size:16;not null;default:text"`
	VoiceCallID          *string `gorm:"size:36;uniqueIndex:messages_voice_item,priority:1"`
	VoiceItemID          *string `gorm:"size:64;uniqueIndex:messages_voice_item,priority:2"`
	WorkspaceID          string  `gorm:"size:128;not null;default:default;index"`
	ID                   string  `gorm:"size:128;primaryKey"`
	Seq                  int64   `gorm:"not null;uniqueIndex:messages_conversation,priority:2;index:messages_replies,priority:3"`
	ConversationID       string  `gorm:"size:128;not null;uniqueIndex:messages_conversation,priority:1;index:messages_replies,priority:1;uniqueIndex:messages_child_round,priority:1"`
	AuthorRole           string  `gorm:"size:32;not null;check:messages_role,author_role IN ('user','agent','child_conversation')"`
	Content              Text    `gorm:"not null"`
	Attachments          JSON    `gorm:"not null;default:('[]')"`
	AuthorUserID         *string `gorm:"size:128"`
	AuthorAgentID        *string `gorm:"size:128"`
	ToAgentIDs           JSON    `gorm:"not null;default:('[]')"`
	ToUserIDs            JSON    `gorm:"not null;default:('[]')"`
	ReplyToMessageID     *string `gorm:"size:128;index:messages_replies,priority:2"`
	AuthorAgentVersionID *string `gorm:"size:128"`
	AuthorConversationID *string `gorm:"size:128;uniqueIndex:messages_child_round,priority:2"`
	AuthorRoundSeq       *int64  `gorm:"uniqueIndex:messages_child_round,priority:3;check:messages_author_identity,(author_role='child_conversation' AND author_conversation_id IS NOT NULL AND author_round_seq IS NOT NULL AND author_round_seq>0 AND author_user_id IS NULL AND author_agent_id IS NULL AND author_agent_version_id IS NULL) OR (author_role IN ('user','agent') AND author_conversation_id IS NULL AND author_round_seq IS NULL)"`
	AgentTargets         JSON    `gorm:"not null;default:('{}')"`
	CreatedAt            int64   `gorm:"autoCreateTime:false;not null"`
}
