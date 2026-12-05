package database

type Attachment struct {
	LegacyStorage  int16  `gorm:"not null;default:0"`
	WorkspaceID    string `gorm:"size:128;not null;default:default;index"`
	ID             string `gorm:"size:128;primaryKey;index:attachments_conversation,priority:3"`
	ConversationID string `gorm:"size:128;not null;uniqueIndex:attachments_path,priority:1;index:attachments_conversation,priority:1"`
	RelativePath   Text   `gorm:"not null"`
	// Index the full canonical path without MySQL's indexed-string length limit.
	PathHash       string  `gorm:"size:64;not null;uniqueIndex:attachments_path,priority:2"`
	Filename       string  `gorm:"size:255;not null"`
	ContentType    string  `gorm:"size:255;not null"`
	SizeBytes      int64   `gorm:"not null;check:attachments_size,size_bytes>=0"`
	SHA256         string  `gorm:"column:sha256;size:64;not null;check:attachments_digest,length(sha256)=64"`
	CreatedBy      string  `gorm:"size:128;not null"`
	Source         string  `gorm:"size:16;not null;check:attachments_source,source IN ('user','device')"`
	DeviceID       *string `gorm:"size:128"`
	CreatedByRunID *string `gorm:"size:128"`
	CreatedAt      int64   `gorm:"autoCreateTime:false;not null;index:attachments_conversation,priority:2"`
}
