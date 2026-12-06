package models

type Agent struct {
	WorkspaceID      string `gorm:"size:128;not null;default:default;index"`
	ID               string `gorm:"size:128;primaryKey"`
	UserID           string `gorm:"size:128;not null;index:agents_user,priority:1"`
	Visibility       string `gorm:"size:16;not null;default:private"`
	CurrentVersionID string `gorm:"size:128;not null"`
	CreatedAt        int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt        int64  `gorm:"autoUpdateTime:false;not null;index:agents_user,priority:2"`
	DeletedAt        *int64
}
