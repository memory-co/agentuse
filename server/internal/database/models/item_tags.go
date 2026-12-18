package models

type ItemTag struct {
	ID        string `gorm:"size:36;primaryKey"`
	Namespace string `gorm:"size:128;not null;uniqueIndex:v2_item_tags_namespace_name,priority:1"`
	Name      string `gorm:"size:64;not null"`
	NameKey   string `gorm:"size:64;not null;uniqueIndex:v2_item_tags_namespace_name,priority:2"`
}

type ItemTagAssignment struct {
	Namespace string `gorm:"size:128;primaryKey;index:v2_item_tag_assignments_tag,priority:1"`
	ItemID    int64  `gorm:"primaryKey;autoIncrement:false;index:v2_item_tag_assignments_tag,priority:3"`
	TagID     string `gorm:"size:36;primaryKey;index:v2_item_tag_assignments_tag,priority:2"`
}
