package models

// The composite key permits exactly one role per resource and subject.
// Owner stays on the resource. NamespaceMembers uses the namespace ID.
type ResourcePermission struct {
	Namespace    string `gorm:"size:128;primaryKey;index:v2_permissions_subject,priority:1"`
	ResourceType string `gorm:"size:16;primaryKey;index:v2_permissions_subject,priority:4"`
	ResourceID   string `gorm:"size:128;primaryKey"`
	SubjectType  string `gorm:"size:24;primaryKey;index:v2_permissions_subject,priority:2"`
	SubjectID    string `gorm:"size:128;primaryKey;index:v2_permissions_subject,priority:3"`
	Role         string `gorm:"size:16;not null"`
	CreatedBy    string `gorm:"size:128;not null"`
	CreatedAt    int64  `gorm:"autoCreateTime:false;not null"`
}
