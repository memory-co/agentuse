package models

type DeviceHarness struct {
	// Stable permission key. Reconnecting updates the report by (device_id, harness).
	ID              string  `gorm:"size:32;not null;uniqueIndex:v2_device_harnesses_id"`
	Namespace       string  `gorm:"size:128;not null;default:default;index"`
	DeviceID        string  `gorm:"size:128;primaryKey"`
	Harness         string  `gorm:"size:128;primaryKey;index:v2_device_harnesses_user_harness,priority:2"`
	UserID          string  `gorm:"size:128;not null;index:v2_device_harnesses_user_harness,priority:1"`
	Version         *string `gorm:"size:512"`
	HarnessRevision Text    `gorm:"not null;default:('')"`
	Models          JSON    `gorm:"not null;default:('[]')"`
	DefaultModel    *string `gorm:"type:text"`
	Usage           *JSON
	UsageUpdatedAt  int64 `gorm:"not null;default:0;autoUpdateTime:false"`
	Capabilities    JSON  `gorm:"not null;default:('[]')"`
	Available       int16 `gorm:"not null;default:0"`
	UpdatedAt       int64 `gorm:"autoUpdateTime:false;not null"`
}
