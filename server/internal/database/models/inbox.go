package models

// Inbox is the persistent entry for one resource in one user's inbox.
type Inbox struct {
	Namespace      string `gorm:"size:128;primaryKey;index:v2_inbox_activity,priority:1;index:v2_inbox_resource,priority:1"`
	UserID         string `gorm:"size:128;primaryKey;index:v2_inbox_activity,priority:2"`
	ResourceType   string `gorm:"size:32;primaryKey;index:v2_inbox_activity,priority:3;index:v2_inbox_resource,priority:2"`
	ResourceID     string `gorm:"size:128;primaryKey;index:v2_inbox_activity,priority:5;index:v2_inbox_resource,priority:3"`
	DecisionCount  int64  `gorm:"not null;default:0"`
	UnreadCount    int64  `gorm:"not null;default:0;check:v2_inbox_unread_count,unread_count>=0"`
	LastActivityAt int64  `gorm:"not null;index:v2_inbox_activity,priority:4"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}

// InboxNotification exists only while the source has an unread event.
// Its first four key columns identify the parent entry without a surrogate ID.
type InboxNotification struct {
	Namespace    string `gorm:"size:128;primaryKey;index:v2_inbox_notification_resource,priority:1"`
	UserID       string `gorm:"size:128;primaryKey"`
	ResourceType string `gorm:"size:32;primaryKey;index:v2_inbox_notification_resource,priority:2"`
	ResourceID   string `gorm:"size:128;primaryKey;index:v2_inbox_notification_resource,priority:3"`
	SourceType   string `gorm:"size:32;primaryKey"`
	SourceID     string `gorm:"size:128;primaryKey"`
	EventType    string `gorm:"size:32;primaryKey"`
	LatestSeq    int64  `gorm:"not null;check:v2_inbox_notification_sequence,latest_seq>0"`
	CreatedAt    int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt    int64  `gorm:"autoUpdateTime:false;not null"`
}
