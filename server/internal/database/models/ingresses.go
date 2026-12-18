package models

// Ingress owns a single route. NodeID and PortID pin its immutable target.
// Closing the route keeps its configuration. Deletion frees the name.
type Ingress struct {
	ID                   string `gorm:"size:128;primaryKey"`
	WorkspaceID          string `gorm:"size:128;not null;uniqueIndex:ingress_name;index:ingress_target"`
	Name                 string `gorm:"size:253;not null;uniqueIndex:ingress_name"`
	Owner                string `gorm:"size:128;not null"`
	NodeID               string `gorm:"size:128;not null;index:ingress_target"`
	PortID               string `gorm:"size:128;not null;index:ingress_target"`
	Type                 string `gorm:"size:32;not null"`
	Config               *JSON
	DesiredState         string `gorm:"size:16;not null"`
	Phase                string `gorm:"size:32;not null;default:Pending"`
	Conditions           *JSON
	Generation           int64 `gorm:"not null;default:1"`
	ObservedGeneration   int64
	ActivationRevision   int64
	TTLMinutes           *int    `gorm:"not null;default:60;check:ingress_ttl,ttl_minutes >= 0"`
	ExpiresAt            *int64  `gorm:"index"`
	ConversationID       *string `gorm:"size:128;index"`
	ParentConversationID *string `gorm:"size:128;index"`
	CreatedByRunID       *string `gorm:"size:128"`
	CreatedAt            int64
	UpdatedAt            int64
}

func (Ingress) TableName() string { return "ingresses" }

// IngressBinding pins one activation to the resolved runtime and listener.
// Retain external identifiers until cleanup is confirmed.
type IngressBinding struct {
	IngressID          string `gorm:"size:128;primaryKey"`
	ActivationRevision int64  `gorm:"primaryKey;autoIncrement:false"`
	RuntimeRevision    int64  `gorm:"not null"`
	SandboxID          string `gorm:"size:255"`
	Upstream           Text
	ListenerNodeID     *string `gorm:"size:128;index"`
	DeviceID           *string `gorm:"size:128;index"`
	ListenAddress      string  `gorm:"size:255"`
	HostPort           *int
	Address            Text
	PreviewID          *string `gorm:"size:128;uniqueIndex"`
	ExternalRefs       *JSON
	LeaseUntil         *int64
	CleanupStatus      string `gorm:"size:32;not null"`
	CreatedAt          int64
	ReleasedAt         *int64
}

// IngressEvent snapshots both sides of the route independently of live rows.
type IngressEvent struct {
	ID                 int64   `gorm:"primaryKey;autoIncrement;index:ingress_events_history,priority:3"`
	WorkspaceID        string  `gorm:"size:128;not null;index:ingress_events_history,priority:1"`
	IngressID          string  `gorm:"size:128;not null;index:ingress_events_history,priority:2"`
	OperationID        *string `gorm:"size:128;index"`
	ActivationRevision int64
	Name               string  `gorm:"size:253;not null"`
	Type               string  `gorm:"size:32;not null"`
	NodeID             string  `gorm:"size:128;not null;index"`
	PortID             string  `gorm:"size:128;not null"`
	PortName           string  `gorm:"size:63"`
	ListenerNodeID     *string `gorm:"size:128"`
	HostPort           *int
	TTLMinutes         int
	ExpiresAt          *int64
	Action             string `gorm:"size:32;not null"`
	OperationActor     `gorm:"embedded"`
	Outcome            string `gorm:"size:32;not null"`
	Reason             Text
	CreatedAt          int64
}
