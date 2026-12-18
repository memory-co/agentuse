package models

type NamespaceMember struct {
	Namespace string `gorm:"size:128;primaryKey"`
	UserID    string `gorm:"size:128;primaryKey;index:v2_namespace_members_user"`
	Role      string `gorm:"size:16;not null"`
}
