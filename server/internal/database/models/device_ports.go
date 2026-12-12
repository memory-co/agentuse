package models

type DevicePort struct {
	ID                   string `gorm:"size:32;primaryKey"`
	WorkspaceID          string `gorm:"size:128;not null;index"`
	DeviceID             string `gorm:"size:128;not null;uniqueIndex:device_ports_target"`
	Port                 int    `gorm:"not null;uniqueIndex:device_ports_target"`
	Name                 string `gorm:"size:128;not null"`
	Enabled              bool   `gorm:"not null"`
	Visibility           string `gorm:"size:16;not null;default:private"`
	TTLMinutes           int    `gorm:"not null;default:0"`
	ExpiresAt            int64  `gorm:"not null;default:0;index"`
	ConversationID       string `gorm:"size:128;not null;default:'';index"`
	ParentConversationID string `gorm:"size:128;not null;default:'';index"`
	AgentID              string `gorm:"size:128;not null;default:''"`
	ParentAgentID        string `gorm:"size:128;not null;default:''"`
	CreatedAt            int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt            int64  `gorm:"autoUpdateTime:false;not null"`
}

// DevicePortEvent snapshots the target independently of the actor and survives deletion.
type DevicePortEvent struct {
	ID                   int64  `gorm:"primaryKey;autoIncrement;index:port_event_device,priority:3"`
	WorkspaceID          string `gorm:"size:128;not null;index:port_event_device,priority:1"`
	DeviceID             string `gorm:"size:128;not null;index:port_event_device,priority:2"`
	PortID               string `gorm:"size:32;not null;index"`
	Port                 int    `gorm:"not null"`
	Name                 string `gorm:"size:128;not null"`
	Visibility           string `gorm:"size:16;not null"`
	TTLMinutes           int    `gorm:"not null"`
	ExpiresAt            int64  `gorm:"not null"`
	Action               string `gorm:"size:24;not null"`
	ActorType            string `gorm:"size:16;not null"`
	UserID               string `gorm:"size:128"`
	AgentID              string `gorm:"size:128"`
	RunID                string `gorm:"size:128;index"`
	ActorDeviceID        string `gorm:"size:128"`
	ActorConversationID  string `gorm:"size:128"`
	ConversationID       string `gorm:"size:128;index"`
	ParentConversationID string `gorm:"size:128;index"`
	CreatedAt            int64  `gorm:"autoCreateTime:false;not null"`
}
