package models

type Page struct {
	Category       string `gorm:"size:32;not null;default:''"`
	ConversationID string `gorm:"size:128;not null;default:'';index"`
	RunID          string `gorm:"size:128;not null;default:''"`
	ID             string `gorm:"size:128;primaryKey"`
	Namespace      string `gorm:"size:128;not null;uniqueIndex:v2_page_name,priority:1"`
	Name           string `gorm:"size:63;not null;uniqueIndex:v2_page_name,priority:2"`
	Title          string `gorm:"size:191;not null"`
	Owner          string `gorm:"size:128;not null"`
	Version        int64  `gorm:"not null"`
	Published      int64  `gorm:"not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
	DeletedAt      *int64
}

type PageAsset struct {
	PageID       string `gorm:"size:128;primaryKey"`
	Version      int64  `gorm:"primaryKey;autoIncrement:false"`
	AssetID      string `gorm:"size:128;primaryKey"`
	AssetVersion int64  `gorm:"not null"`
}

// Keep old explicit embeds working without exposing drafts.
type PagePublication struct {
	PageID  string `gorm:"size:128;primaryKey"`
	Version int64  `gorm:"primaryKey;autoIncrement:false"`
}
