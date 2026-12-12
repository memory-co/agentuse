package models

type DevicePort struct {
	ID          string `gorm:"size:32;primaryKey"`
	WorkspaceID string `gorm:"size:128;not null;index"`
	DeviceID    string `gorm:"size:128;not null;uniqueIndex:device_ports_target"`
	Port        int    `gorm:"not null;uniqueIndex:device_ports_target"`
	Name        string `gorm:"size:128;not null"`
	Enabled     bool   `gorm:"not null"`
	Visibility  string `gorm:"size:16;not null;default:private"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt   int64  `gorm:"autoUpdateTime:false;not null"`
}
