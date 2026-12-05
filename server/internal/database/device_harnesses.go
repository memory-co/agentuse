package database

type DeviceHarness struct {
	WorkspaceID     string  `gorm:"size:128;not null;default:default;index"`
	DeviceID        string  `gorm:"size:128;primaryKey"`
	Harness         string  `gorm:"size:128;primaryKey;index:device_harnesses_user_harness,priority:2"`
	UserID          string  `gorm:"size:128;not null;index:device_harnesses_user_harness,priority:1"`
	Version         *string `gorm:"size:512"`
	HarnessRevision Text    `gorm:"not null;default:('')"`
	Capabilities    JSON    `gorm:"not null;default:('[]')"`
	Available       int16   `gorm:"not null;default:0"`
	Enabled         int16   `gorm:"not null;default:0"`
	UpdatedAt       int64   `gorm:"autoUpdateTime:false;not null"`
}
