package models

// View stores one saved configuration for a workspace and its owner.
type View struct {
	WorkspaceID string `gorm:"size:128;primaryKey"`
	Kind        string `gorm:"size:32;primaryKey"`
	Owner       string `gorm:"size:128;primaryKey"`
	ViewKey     string `gorm:"size:128;primaryKey"`
	Name        string `gorm:"size:191;not null"`
	Public      bool   `gorm:"not null"`
	Config      JSON   `gorm:"not null"`
}
