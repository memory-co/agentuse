package models

type DeviceCertificate struct {
	Namespace  string `gorm:"size:128;not null;default:default;index"`
	Serial     string `gorm:"size:64;primaryKey"`
	DeviceID   string `gorm:"size:128;not null;index:v2_device_certificates_device"`
	Generation int64  `gorm:"not null"`
	KeyHash    string `gorm:"size:64;not null"`
	NotBefore  int64  `gorm:"not null"`
	NotAfter   int64  `gorm:"not null"`
	RevokedAt  *int64
}
