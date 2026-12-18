package models

type AgentVersion struct {
	Namespace    string `gorm:"size:128;not null;default:default;index"`
	ID           string `gorm:"size:128;primaryKey"`
	AgentID      string `gorm:"size:128;not null;uniqueIndex:v2_agent_versions_agent,priority:1"`
	Version      int64  `gorm:"not null;uniqueIndex:v2_agent_versions_agent,priority:2;check:v2_agent_versions_positive,version>0"`
	Avatar       Text   `gorm:"not null;default:('')"`
	Name         Text   `gorm:"not null"`
	Description  Text   `gorm:"not null;default:('')"`
	Manager      Text   `gorm:"not null"`
	Executors    Text   `gorm:"not null"`
	Instructions Text   `gorm:"not null;default:('')"`
	CreatedAt    int64  `gorm:"autoCreateTime:false;not null"`
}
