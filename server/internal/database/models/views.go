package models

// View uses an empty Namespace for account-wide decision views.
type View struct {
	Category  string `gorm:"size:32;not null;default:''"`
	Namespace string `gorm:"size:128;primaryKey"`
	Kind      string `gorm:"size:32;primaryKey"`
	Owner     string `gorm:"size:128;primaryKey"`
	ViewKey   string `gorm:"size:128;primaryKey"`
	Name      string `gorm:"size:191;not null"`
	Public    bool   `gorm:"not null"`
	Config    JSON   `gorm:"not null"`
}
