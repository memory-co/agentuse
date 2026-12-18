package models

type ItemFollower struct {
	Namespace        string `gorm:"size:128;primaryKey;index:v2_item_followers_inbox,priority:1"`
	ItemID           int64  `gorm:"primaryKey;autoIncrement:false"`
	UserID           string `gorm:"size:128;primaryKey;index:v2_item_followers_inbox,priority:2"`
	Level            string `gorm:"size:16;not null;check:v2_item_followers_level,level IN ('updates','conversation')"`
	UpdatesAt        int64  `gorm:"not null;default:0"`
	UpdatesSeq       int64  `gorm:"not null;default:0"`
	UpdatesRead      int64  `gorm:"not null;default:0"`
	ConversationAt   int64  `gorm:"not null;default:0"`
	ConversationSeq  int64  `gorm:"not null;default:0"`
	ConversationRead int64  `gorm:"not null;default:0"`
}
