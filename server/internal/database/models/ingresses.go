package models

// Ingress owns a single route. NodeID and PortID pin its immutable target.
// Closing the route keeps its configuration. Deletion frees the name.
type Ingress struct {
	ID                 string `gorm:"size:128;primaryKey"`
	WorkspaceID        string `gorm:"size:128;not null;uniqueIndex:ingress_name;index:ingress_target"`
	Name               string `gorm:"size:253;not null;uniqueIndex:ingress_name"`
	Owner              string `gorm:"size:128;not null"`
	NodeID             string `gorm:"size:128;not null;index:ingress_target"`
	PortID             string `gorm:"size:128;not null;index:ingress_target"`
	Type               string `gorm:"size:32;not null"`
	Config             *JSON
	DesiredState       string `gorm:"size:16;not null"`
	Phase              string `gorm:"size:32;not null;default:Pending"`
	Conditions         *JSON
	Generation         int64 `gorm:"not null;default:1"`
	ObservedGeneration int64
	ActivationRevision int64
	// Binding contains only the current activation. Keep indexed lookup
	// keys alongside the JSON driver details for revocation and routing.
	RuntimeRevision      *int64
	ListenerNodeID       *string `gorm:"size:128;index"`
	DeviceID             *string `gorm:"size:128;index"`
	PreviewID            *string `gorm:"size:128;uniqueIndex"`
	LeaseUntil           *int64
	Binding              *JSON
	TTLMinutes           *int    `gorm:"not null;default:60;check:ingress_ttl,ttl_minutes >= 0"`
	ExpiresAt            *int64  `gorm:"index"`
	ConversationID       *string `gorm:"size:128;index"`
	ParentConversationID *string `gorm:"size:128;index"`
	CreatedByRunID       *string `gorm:"size:128"`
	CreatedAt            int64
	UpdatedAt            int64
}

func (Ingress) TableName() string { return "ingresses" }
