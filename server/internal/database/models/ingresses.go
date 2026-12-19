package models

// Ingress owns a single route. NodeID and PortID pin its immutable target.
// Closing the route keeps its configuration. Deletion frees the name.
type Ingress struct {
	ID                 string `gorm:"size:128;primaryKey"`
	Namespace          string `gorm:"size:128;not null;uniqueIndex:v2_ingress_name;index:v2_ingress_target"`
	Name               string `gorm:"size:253;not null;uniqueIndex:v2_ingress_name"`
	Owner              string `gorm:"size:128;not null"`
	NodeID             string `gorm:"size:128;not null;index:v2_ingress_target"`
	PortID             string `gorm:"size:128;not null;index:v2_ingress_target"`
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
	TTLMinutes           *int    `gorm:"not null;default:60;check:v2_ingress_ttl,ttl_minutes >= 0"`
	ExpiresAt            *int64  `gorm:"index"`
	ConversationID       *string `gorm:"size:128;index"`
	ParentConversationID *string `gorm:"size:128;index"`
	DisplayName          string  `gorm:"size:128"`
	AgentID              string  `gorm:"size:128"`
	ParentAgentID        string  `gorm:"size:128"`
	CreatedByRunID       *string `gorm:"size:128"`
	CreatedAt            int64
	UpdatedAt            int64
}

// PortPreview is a read-only projection of an ingress and its TCP target.
type PortPreview struct {
	ID, Namespace, NodeID, DeviceID, TargetID, Name              string
	Port, TTLMinutes                                             int
	Enabled                                                      bool
	ExpiresAt, CreatedAt, UpdatedAt                              int64
	ConversationID, ParentConversationID, AgentID, ParentAgentID string
}

func (PortPreview) TableName() string { return TablePrefix + "port_previews" }

// PortSnapshot is the immutable operation payload, never a separate table.
type PortSnapshot struct {
	NodeID               string `json:"node_id"`
	DeviceID             string `json:"device_id"`
	PortID               string `json:"port_id"`
	Name                 string `json:"name"`
	Port                 int    `json:"port"`
	TTLMinutes           int    `json:"ttl_minutes"`
	ExpiresAt            int64  `json:"expires_at"`
	UserID               string `json:"user_id,omitempty"`
	ActorDeviceID        string `json:"actor_device_id,omitempty"`
	ActorConversationID  string `json:"actor_conversation_id,omitempty"`
	ConversationID       string `json:"conversation_id,omitempty"`
	ParentConversationID string `json:"parent_conversation_id,omitempty"`
}

// Route maps public preview settings to their backing proxy ingress.
func (row PortPreview) Route(owner, run string) Ingress {
	route := Ingress{
		ID: row.ID, Namespace: row.Namespace, Name: "preview-" + row.ID, DisplayName: row.Name, Owner: owner,
		NodeID: row.NodeID, PortID: row.TargetID, Type: "agentuse-proxy", DeviceID: &row.DeviceID, PreviewID: &row.ID,
		TTLMinutes: &row.TTLMinutes, DesiredState: "Closed", Phase: "Closed", CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.Enabled {
		route.DesiredState, route.Phase = "Open", "Active"
	}
	if row.ExpiresAt > 0 {
		route.ExpiresAt = &row.ExpiresAt
	}
	if row.ConversationID != "" {
		route.ConversationID = &row.ConversationID
		route.AgentID = row.AgentID
		if run != "" {
			route.CreatedByRunID = &run
		}
		if row.ParentConversationID != "" {
			route.ParentConversationID = &row.ParentConversationID
			route.ParentAgentID = row.ParentAgentID
		}
	}
	return route
}
