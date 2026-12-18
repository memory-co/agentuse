package models

type User struct {
	ID                  string  `gorm:"size:128;primaryKey"`
	Name                string  `gorm:"size:191;not null;uniqueIndex:v2_users_name"`
	Email               string  `gorm:"size:254;not null;uniqueIndex:v2_users_email;check:v2_users_email_nonempty,email <> ''"`
	OneTimePasswordHash *string `gorm:"size:64"`
	PasswordHash        *string `gorm:"size:60"`
	AuthVersion         int64   `gorm:"not null;default:1"`
	Role                string  `gorm:"size:16;not null;default:user"`
	TokenHash           string  `gorm:"size:64;not null;uniqueIndex:v2_users_token"`
	CreatedAt           int64   `gorm:"autoCreateTime:false;not null"`
}
