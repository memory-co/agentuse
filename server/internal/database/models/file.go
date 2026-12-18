package models

type File struct {
	Namespace      string `gorm:"size:128;not null;primaryKey"`
	SHA256         string `gorm:"column:sha256;size:64;not null;primaryKey;check:v2_file_digest,length(sha256)=64"`
	SizeBytes      int64  `gorm:"not null;check:v2_file_size,size_bytes>=0"`
	StorageBackend string `gorm:"size:16;not null;check:v2_file_backend,storage_backend IN ('local','oss','s3')"`
	StoragePath    Text   `gorm:"not null"`
}
