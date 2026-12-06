package models

type FileUse struct {
	ID          string  `gorm:"size:128;primaryKey"`
	WorkspaceID string  `gorm:"size:128;not null;uniqueIndex:file_use_version,priority:1;index:file_use_blob,priority:1"`
	ScopeKind   string  `gorm:"size:32;not null;uniqueIndex:file_use_version,priority:2"`
	ScopeID     string  `gorm:"size:128;not null;uniqueIndex:file_use_version,priority:3"`
	Path        Text    `gorm:"not null"`
	PathHash    string  `gorm:"size:64;not null;uniqueIndex:file_use_version,priority:4"`
	Version     int64   `gorm:"not null;uniqueIndex:file_use_version,priority:5;check:file_use_positive_version,version>0"`
	FileSHA256  *string `gorm:"column:file_sha256;size:64;index:file_use_blob,priority:2"`
	File        *File   `gorm:"foreignKey:WorkspaceID,FileSHA256;references:WorkspaceID,SHA256;constraint:OnDelete:RESTRICT"`
	Filename    string  `gorm:"size:255;not null"`
	ContentType string  `gorm:"size:255;not null"`
	CreatedAt   int64   `gorm:"autoCreateTime:false;not null"`
	CreatedBy   string  `gorm:"size:128;not null"`
	Source      string  `gorm:"size:16;not null;check:file_use_source,source IN ('user','device')"`
	DeviceID    *string `gorm:"size:128;index"`
	RunID       *string `gorm:"size:128;index"`
}

func (FileUse) TableName() string { return "file_use" }
