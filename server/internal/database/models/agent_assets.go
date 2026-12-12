package models

type AgentAsset struct {
	WorkspaceID    string `gorm:"size:128;not null;default:default;index"`
	AgentVersionID string `gorm:"size:128;primaryKey;uniqueIndex:agent_assets_position,priority:1"`
	AssetID        string `gorm:"size:128;primaryKey"`
	AssetVersion   int64  `gorm:"not null;check:asset_version>0"`
	Position       int64  `gorm:"not null;uniqueIndex:agent_assets_position,priority:2;check:agent_assets_position_valid,position>=0"`
}
