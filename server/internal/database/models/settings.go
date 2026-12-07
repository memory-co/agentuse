package models

const ServerSecuritySettingKey = "server.security"

type Setting struct {
	Key   string `gorm:"column:setting_key;size:128;primaryKey"`
	Value []byte `gorm:"not null"`
}
