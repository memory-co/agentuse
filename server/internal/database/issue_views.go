package database

type IssueView struct {
	ID          string `gorm:"size:128;primaryKey"`
	WorkspaceID string `gorm:"size:128;not null;index:issue_view_workspace"`
	Name        string `gorm:"size:191;not null"`
	Owner       string `gorm:"size:128;not null"`
	Public      bool   `gorm:"not null"`
	Scope       string `gorm:"size:16;not null"`
	Status      string `gorm:"size:16;not null"`
	Layout      string `gorm:"size:16;not null"`
	Execution   string `gorm:"size:16;not null"`
}
