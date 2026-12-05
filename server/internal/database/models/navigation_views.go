package models

// NavigationView stores the private navigation order for one presentation.
type NavigationView struct {
	WorkspaceID string `gorm:"size:128;primaryKey"`
	UserID      string `gorm:"size:128;primaryKey"`
	Surface     string `gorm:"size:16;primaryKey"`
	Items       JSON   `gorm:"not null"`
}
