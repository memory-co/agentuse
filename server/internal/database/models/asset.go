package models

const (
	AssetScopeKind   = "asset"
	AssetContentPath = "content"
)

type Asset struct {
	Category       string  `gorm:"size:32;not null;default:''"`
	Code           *string `gorm:"size:128;uniqueIndex:v2_asset_code,priority:2"`
	ID             string  `gorm:"size:128;primaryKey"`
	Namespace      string  `gorm:"size:128;not null;index:v2_asset_namespace;uniqueIndex:v2_asset_code,priority:1;index:v2_asset_source,priority:1"`
	Kind           string  `gorm:"size:16;not null;index"`
	Name           string  `gorm:"size:191;not null"`
	Description    Text    `gorm:"not null"`
	DeletedAt      *int64
	Owner          string `gorm:"size:128;not null"`
	ConversationID string `gorm:"size:128;not null;index:v2_asset_source,priority:2"`
	AttachmentID   string `gorm:"size:128;not null;index:v2_asset_source,priority:3"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}
