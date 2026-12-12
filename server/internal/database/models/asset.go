package models

const (
	AssetScopeKind   = "asset"
	AssetContentPath = "content"
)

type Asset struct {
	Code           *string `gorm:"size:128;uniqueIndex:asset_code,priority:2"`
	ID             string  `gorm:"size:128;primaryKey"`
	WorkspaceID    string  `gorm:"size:128;not null;index:asset_workspace;uniqueIndex:asset_code,priority:1;index:asset_source,priority:1"`
	Kind           string  `gorm:"size:16;not null;index"`
	Name           string  `gorm:"size:191;not null"`
	Description    Text    `gorm:"not null"`
	Visibility     string  `gorm:"size:16;not null"`
	DeletedAt      *int64
	Owner          string `gorm:"size:128;not null"`
	ConversationID string `gorm:"size:128;not null;index:asset_source,priority:2"`
	AttachmentID   string `gorm:"size:128;not null;index:asset_source,priority:3"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt      int64  `gorm:"autoUpdateTime:false;not null"`
}

func (Asset) TableName() string { return "asset" }
