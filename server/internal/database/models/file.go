package models

type File struct {
	SHA256      string `gorm:"column:sha256;size:64;primaryKey;check:file_digest,length(sha256)=64"`
	StoragePath string `gorm:"size:255;not null;uniqueIndex"`
}

func (File) TableName() string { return "file" }
