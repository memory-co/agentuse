package database

type AgentVersionSkill struct {
	WorkspaceID    string `gorm:"size:128;not null;default:default;index"`
	AgentVersionID string `gorm:"size:128;primaryKey;uniqueIndex:agent_version_skills_position,priority:1"`
	SkillID        string `gorm:"size:128;primaryKey"`
	SkillVersionID string `gorm:"size:128;not null;index:agent_version_skills_version"`
	Position       int64  `gorm:"not null;uniqueIndex:agent_version_skills_position,priority:2;check:agent_version_skills_position_valid,position>=0"`
}
