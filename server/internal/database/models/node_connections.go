package models

// NodeComponent identifies one installation. Unknown observations are nil.
// One installation can register multiple workspace connections.
type NodeComponent struct {
	ID             string `gorm:"size:128;primaryKey"`
	NodeID         string `gorm:"size:128;not null;uniqueIndex:node_installation"`
	InstallationID string `gorm:"size:128;not null;uniqueIndex:node_installation"`
	Kind           string `gorm:"size:16;not null"`
	ContainerName  string `gorm:"size:63"`
	Installed      *bool
	Running        *bool
	Version        string `gorm:"size:128"`
	Source         string `gorm:"size:64"`
	ObservedAt     *int64
}

// NodeConnection attaches an existing device registration to one Client
// installation. Device owns the workspace, credentials, heartbeat and harnesses.
type NodeConnection struct {
	DeviceID    string `gorm:"size:128;primaryKey"`
	ComponentID string `gorm:"size:128;not null;index"`
	CreatedAt   int64
}
