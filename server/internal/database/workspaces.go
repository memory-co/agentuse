package database

type Workspace struct {
	ID        string `gorm:"size:128;primaryKey"`
	Name      string `gorm:"size:191;not null"`
	CreatedBy string `gorm:"size:128;not null"`
	CreatedAt int64  `gorm:"autoCreateTime:false;not null"`
}
