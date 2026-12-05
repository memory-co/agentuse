package database

type Conversation struct {
	WorkspaceID          string  `gorm:"size:128;not null;default:default;index"`
	ID                   string  `gorm:"size:128;primaryKey;index:conversations_parent,priority:3"`
	UserID               string  `gorm:"size:128;not null;index:conversations_user,priority:1"`
	CreatedBy            string  `gorm:"size:128;not null;index:conversations_created_by,priority:1"`
	ParentConversationID *string `gorm:"size:128;index:conversations_parent,priority:1;check:conversations_parent_mode,parent_conversation_id IS NULL OR mode='single'"`
	ParentAgentID        *string `gorm:"size:128;check:conversations_parent_identity,(parent_conversation_id IS NULL AND parent_agent_id IS NULL) OR (parent_conversation_id IS NOT NULL AND parent_agent_id IS NOT NULL)"`
	Mode                 string  `gorm:"size:16;not null;default:single;check:conversations_mode,mode IN ('single','collaborative')"`
	Title                Text    `gorm:"not null;default:('')"`
	Status               string  `gorm:"size:16;not null;default:idle;index:conversations_status,priority:1"`
	CreatedAt            int64   `gorm:"autoCreateTime:false;not null"`
	UpdatedAt            int64   `gorm:"autoUpdateTime:false;not null;index:conversations_parent,priority:2;index:conversations_status,priority:2;index:conversations_user,priority:2;index:conversations_created_by,priority:2"`
}
