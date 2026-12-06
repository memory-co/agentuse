package models

type ItemRelation struct {
	WorkspaceID   string `gorm:"size:128;primaryKey;index:item_relations_related,priority:1"`
	ItemID        int64  `gorm:"primaryKey;autoIncrement:false"`
	RelatedItemID int64  `gorm:"primaryKey;autoIncrement:false;index:item_relations_related,priority:2"`
	CreatedAt     int64  `gorm:"autoCreateTime:false;not null"`
	DeletedAt     *int64
}
