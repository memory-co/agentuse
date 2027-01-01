package models

// Channel is an installation of a chat app. A single app must not have
// competing connections delivering the same stream to different namespaces.
type Channel struct {
	ID          string `gorm:"size:128;primaryKey"`
	Namespace   string `gorm:"size:128;not null;uniqueIndex:v2_channels_name"`
	Name        string `gorm:"size:63;not null;uniqueIndex:v2_channels_name"`
	Platform    string `gorm:"size:32;not null;uniqueIndex:v2_channels_app"`
	AppID       string `gorm:"size:128;not null;uniqueIndex:v2_channels_app"`
	Credentials []byte `json:"-"`
	SyncRules   JSON   `gorm:"not null"`
	NodeID      string `gorm:"size:128;uniqueIndex:v2_channels_node"`
	CreatedBy   string `gorm:"size:128;not null"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt   int64  `gorm:"autoUpdateTime:false;not null"`
}
