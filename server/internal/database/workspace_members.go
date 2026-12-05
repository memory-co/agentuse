package database

type WorkspaceMember struct {
	WorkspaceID string `gorm:"size:128;primaryKey"`
	UserID      string `gorm:"size:128;primaryKey;index:workspace_members_user"`
	Role        string `gorm:"size:16;not null"`
}
