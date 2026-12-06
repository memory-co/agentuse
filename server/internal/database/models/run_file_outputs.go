package models

// RunFileOutput links a Run to one immutable file version.
type RunFileOutput struct {
	WorkspaceID string   `gorm:"size:128;not null;index:run_file_outputs_run,priority:1"`
	RunID       string   `gorm:"size:128;not null;index:run_file_outputs_run,priority:2"`
	FileUseID   string   `gorm:"size:128;primaryKey"`
	Run         *Run     `gorm:"foreignKey:RunID;references:ID;constraint:OnDelete:RESTRICT"`
	FileUse     *FileUse `gorm:"foreignKey:FileUseID;references:ID;constraint:OnDelete:RESTRICT"`
}
