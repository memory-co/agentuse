package models

type Agent struct {
	Category         string `gorm:"size:32;not null;default:''"`
	Namespace        string `gorm:"size:128;not null;default:default;index"`
	ID               string `gorm:"size:128;primaryKey"`
	UserID           string `gorm:"size:128;not null;index:v2_agents_user,priority:1"`
	CurrentVersionID string `gorm:"size:128;not null"`
	CreatedAt        int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt        int64  `gorm:"autoUpdateTime:false;not null;index:v2_agents_user,priority:2"`
	DeletedAt        *int64
}
