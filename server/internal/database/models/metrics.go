package models

type MetricSeries struct {
	ID          int64  `gorm:"primaryKey;autoIncrement"`
	WorkspaceID string `gorm:"size:128;not null;index:metric_lookup,priority:1"`
	Name        string `gorm:"size:128;not null;index:metric_lookup,priority:2"`
	Fingerprint string `gorm:"size:64;not null;uniqueIndex"`
	Labels      JSON   `gorm:"not null"`
	CreatedAt   int64
}

func (MetricSeries) TableName() string { return "metric_series" }

type MetricSample struct {
	SeriesID    int64   `gorm:"primaryKey;autoIncrement:false"`
	TimestampMS int64   `gorm:"column:timestamp_ms;primaryKey;autoIncrement:false;index"`
	Value       float64 `gorm:"not null"`
}
