package database

import (
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// JSON and Text describe storage types, independently of the public SDK models.
type JSON string

func (JSON) GormDataType() string { return "json" }
func (JSON) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "jsonb"
	case "mysql":
		return "json"
	default:
		return "text"
	}
}

type Text string

func (Text) GormDataType() string { return "text" }
func (Text) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Dialector.Name() == "mysql" {
		return "longtext"
	}
	return "text"
}
