package database

type Workspace struct {
	ID        string `gorm:"size:128;primaryKey"`
	Name      string `gorm:"size:191;not null"`
	CreatedBy string `gorm:"size:128;not null"`
	CreatedAt int64  `gorm:"autoCreateTime:false;not null"`
}

type WorkspaceMember struct {
	WorkspaceID string `gorm:"size:128;primaryKey"`
	UserID      string `gorm:"size:128;primaryKey;index:workspace_members_user"`
	Role        string `gorm:"size:16;not null"`
}
