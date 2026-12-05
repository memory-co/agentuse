package database

type AssetReference struct {
	ID             string `gorm:"size:128;primaryKey"`
	WorkspaceID    string `gorm:"size:128;not null;index:asset_workspace"`
	Kind           string `gorm:"size:16;not null"`
	Name           string `gorm:"size:191;not null"`
	Owner          string `gorm:"size:128;not null"`
	URL            Text   `gorm:"not null"`
	ConversationID string `gorm:"size:128;not null"`
	AttachmentID   string `gorm:"size:128;not null"`
	CreatedAt      int64  `gorm:"autoCreateTime:false;not null"`
}

type IssueView struct {
	ID          string `gorm:"size:128;primaryKey"`
	WorkspaceID string `gorm:"size:128;not null;index:issue_view_workspace"`
	Name        string `gorm:"size:191;not null"`
	Owner       string `gorm:"size:128;not null"`
	Public      bool   `gorm:"not null"`
	Scope       string `gorm:"size:16;not null"`
	Status      string `gorm:"size:16;not null"`
	Layout      string `gorm:"size:16;not null"`
	Execution   string `gorm:"size:16;not null"`
}
