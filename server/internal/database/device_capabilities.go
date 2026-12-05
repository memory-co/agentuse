package database

type DeviceCapability struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	DeviceID    string `gorm:"size:128;primaryKey"`
	Capability  string `gorm:"size:128;primaryKey"`
}
