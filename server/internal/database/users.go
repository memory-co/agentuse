package database

type User struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	ID          string `gorm:"size:128;primaryKey"`
	Name        string `gorm:"size:191;not null;uniqueIndex:users_name"`
	Role        string `gorm:"size:16;not null;default:user"`
	TokenHash   string `gorm:"size:64;not null;uniqueIndex:users_token"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;not null"`
}
