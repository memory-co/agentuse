package database

type SkillVersion struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	ID          string `gorm:"size:128;primaryKey"`
	SkillID     string `gorm:"size:128;not null;uniqueIndex:skill_versions_skill,priority:1"`
	Version     int64  `gorm:"not null;uniqueIndex:skill_versions_skill,priority:2;check:skill_versions_positive,version>0"`
	Name        Text   `gorm:"not null"`
	Description Text   `gorm:"not null"`
	PackagePath string `gorm:"size:512;not null;uniqueIndex:skill_versions_package"`
	SHA256      string `gorm:"column:sha256;size:64;not null"`
	SizeBytes   int64  `gorm:"not null;check:skill_versions_size,size_bytes>0"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;not null"`
}
