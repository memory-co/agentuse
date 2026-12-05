package database

type RunInput struct {
	WorkspaceID string `gorm:"size:128;not null;default:default;index"`
	RunID       string `gorm:"size:128;primaryKey;uniqueIndex:run_inputs_message,priority:1"`
	InputID     string `gorm:"size:128;primaryKey"`
	MessageID   string `gorm:"size:128;not null;uniqueIndex:run_inputs_message,priority:2;index:run_inputs_source"`
	CreatedAt   int64  `gorm:"autoCreateTime:false;not null"`
}
