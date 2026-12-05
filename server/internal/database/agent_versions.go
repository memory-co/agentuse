package database

type AgentVersion struct {
	WorkspaceID  string `gorm:"size:128;not null;default:default;index"`
	ID           string `gorm:"size:128;primaryKey"`
	AgentID      string `gorm:"size:128;not null;uniqueIndex:agent_versions_agent,priority:1"`
	Version      int64  `gorm:"not null;uniqueIndex:agent_versions_agent,priority:2;check:agent_versions_positive,version>0"`
	Name         Text   `gorm:"not null"`
	Description  Text   `gorm:"not null;default:('')"`
	DeviceID     string `gorm:"size:128;not null"`
	Harness      string `gorm:"size:128;not null"`
	Model        *Text
	Instructions Text  `gorm:"not null;default:('')"`
	CreatedAt    int64 `gorm:"autoCreateTime:false;not null"`
}
