package models

// ServerExport represents a single instance-wide export. Only a running
// job has a non-null marker, making the exclusion work across replicas.
type ServerExport struct {
	Phase              string `gorm:"size:24;not null"`
	PhaseCurrent       int64  `gorm:"not null"`
	PhaseTotal         int64  `gorm:"not null"`
	UpdatedAt          int64  `gorm:"autoUpdateTime:false;not null"`
	ID                 string `gorm:"size:36;primaryKey"`
	RequestedBy        string `gorm:"size:128;not null"`
	IncludeAttachments bool   `gorm:"not null"`
	Status             string `gorm:"size:16;not null"`
	ActiveMarker       *int16 `gorm:"uniqueIndex:v2_server_exports_active"`
	CreatedAt          int64  `gorm:"autoCreateTime:false;not null;index"`
	CompletedAt        *int64
	SizeBytes          int64  `gorm:"not null"`
	SHA256             string `gorm:"column:sha256;size:64;not null"`
	RowCount           int64  `gorm:"not null"`
	FileCount          int64  `gorm:"not null"`
	Error              string `gorm:"size:255;not null"`
}
