package models

type Inbox struct {
	WorkspaceID     string `gorm:"size:128;primaryKey;index:inbox_activity,priority:1"`
	ConversationID  string `gorm:"size:128;primaryKey;index:inbox_activity,priority:4"`
	UserID          string `gorm:"size:128;primaryKey;index:inbox_activity,priority:2"`
	LastActivityAt  int64  `gorm:"not null;index:inbox_activity,priority:3"`
	LastIncomingSeq int64  `gorm:"not null"`
	LastReadSeq     int64  `gorm:"not null"`
}

func (Inbox) TableName() string { return "inbox" }
