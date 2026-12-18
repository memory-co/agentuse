package models

type Namespace struct {
	ID         string `gorm:"size:128;primaryKey"`
	Name       string `gorm:"size:191;not null"`
	ItemCode   string `gorm:"size:32;not null;default:issue"`
	ItemName   string `gorm:"size:40;not null;default:问题"`
	ItemIcon   string `gorm:"size:64;not null;default:list-checks"`
	Navigation *JSON
	CreatedBy  string `gorm:"size:128;not null"`
	CreatedAt  int64  `gorm:"autoCreateTime:false;not null"`
}
