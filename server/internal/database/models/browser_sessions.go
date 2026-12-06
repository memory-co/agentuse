package models

type BrowserSession struct {
	TokenHash string `gorm:"size:64;primaryKey"`
	UserID    string `gorm:"size:128;not null;index"`
	ExpiresAt int64  `gorm:"not null;index"`
}
