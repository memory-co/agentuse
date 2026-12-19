package models

// Provider holds one namespace-scoped authorization. Credentials are sealed
// before persistence and excluded from every public projection and export.
type Provider struct {
	ID          string `gorm:"size:128;primaryKey"`
	Namespace   string `gorm:"size:128;not null;uniqueIndex:v2_provider_name"`
	Name        string `gorm:"size:63;not null;uniqueIndex:v2_provider_name"`
	Type        string `gorm:"size:32;not null"`
	Account     string `gorm:"size:128;not null"`
	AuthType    string `gorm:"size:32;not null"`
	Credentials []byte `json:"-"`
	Inventory   *JSON  `json:"-"`
	Spec        JSON   `gorm:"not null"`
	Status      JSON   `gorm:"not null"`
	CreatedBy   string `gorm:"size:128;not null"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt   int64  `gorm:"autoUpdateTime:false;not null"`
}
