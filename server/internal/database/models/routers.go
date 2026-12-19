package models

// Module and category are stable. NULL paths allow many categories without a menu.
type Router struct {
	Namespace string  `gorm:"size:128;primaryKey;uniqueIndex:v2_router_path,priority:1"`
	Module    string  `gorm:"size:32;primaryKey"`
	Category  string  `gorm:"size:32;primaryKey"`
	Path      *string `gorm:"size:32;uniqueIndex:v2_router_path,priority:2"`
	Name      string  `gorm:"size:40;not null"`
	Icon      string  `gorm:"size:64;not null"`
	Aliases   JSON    `gorm:"not null"`
	CreatedAt int64   `gorm:"autoCreateTime:false;not null"`
	UpdatedAt int64   `gorm:"autoUpdateTime:false;not null"`
}
