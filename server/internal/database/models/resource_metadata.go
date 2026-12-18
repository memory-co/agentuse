package models

type ResourceMetadata struct {
	Namespace   string `gorm:"size:128;primaryKey;uniqueIndex:v2_resource_identity"`
	Resource    string `gorm:"size:32;primaryKey;uniqueIndex:v2_resource_identity"`
	Name        string `gorm:"size:253;primaryKey"`
	ResourceID  string `gorm:"size:128;not null;uniqueIndex:v2_resource_identity"`
	Revision    string `gorm:"size:36;not null"`
	Labels      Text   `gorm:"not null"`
	Annotations Text   `gorm:"not null"`
}
