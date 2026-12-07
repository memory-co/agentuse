package models

type ServerSecurity struct {
	ID        int    `gorm:"primaryKey;autoIncrement:false;check:server_security_singleton,id=1"`
	Version   int    `gorm:"not null"`
	ServerID  string `gorm:"size:64;not null"`
	Encrypted bool   `gorm:"not null"`
	Payload   []byte `gorm:"not null"`
}

func (ServerSecurity) TableName() string { return "server_security" }
