package database

import "github.com/memory-co/agentuse/server/internal/database/models"

// Frozen staging layout for offline v1 imports.
func (legacyNode) TableName() string        { return "v2_import_nodes" }
func (legacyNodeClosure) TableName() string { return "v2_import_node_closure" }
func (legacyClient) TableName() string      { return "v2_import_clients" }

type legacyNode struct {
	ID              string  `gorm:"size:128;primaryKey"`
	ParentNodeID    *string `gorm:"size:128;index;check:v2_nodes_not_self,parent_node_id <> id"`
	Namespace       string  `gorm:"size:128;not null;default:default;uniqueIndex:v2_nodes_namespace_name;uniqueIndex:v2_nodes_external_identity"`
	Name            string  `gorm:"size:253;not null;default:'';uniqueIndex:v2_nodes_namespace_name"`
	Owner           string  `gorm:"size:128;not null;default:''"`
	Type            string  `gorm:"size:32;not null"`
	Provider        string  `gorm:"size:32;not null"`
	CloudProfileRef *string `gorm:"size:128"`
	// IdentityHash covers provider, account/host, scope, kind and external
	// ID. Multiple profiles discovering a node in this namespace share it.
	IdentityHash     *string `gorm:"size:64;uniqueIndex:v2_nodes_external_identity"`
	ExternalIdentity *models.JSON
	Management       string `gorm:"size:16;not null;default:observed;check:v2_nodes_management,management IN ('observed','managed')"`
	// Policy on this child's direct parent edge. No database ON DELETE CASCADE:
	// the service must revoke ingress and confirm runtime cleanup first.
	DeletionPolicy       string  `gorm:"size:16;not null;default:restrict;check:v2_nodes_deletion_policy,deletion_policy = 'restrict' OR (deletion_policy = 'cascade' AND management = 'managed' AND parent_node_id IS NOT NULL)"`
	CreatedByNodeID      *string `gorm:"size:128"`
	CreatedByRunID       *string `gorm:"size:128"`
	CreatedBy            string  `gorm:"size:128"`
	ConversationID       *string `gorm:"size:128;index"`
	ParentConversationID *string `gorm:"size:128;index"`

	// Provider-specific spec includes volumes, initContainers and containers.
	Spec               *models.JSON
	DesiredState       string `gorm:"size:32"`
	Generation         int64  `gorm:"not null;default:1"`
	ObservedGeneration int64  `gorm:"not null"`
	Status             models.NodeStatus
	Ports              *models.JSON
	Phase              string `gorm:"size:32;not null;default:Unknown"`
	Conditions         *models.JSON
	// Components stores observed Server/Client installations, never credentials.
	Components *models.JSON
	// Containers stores member status and previous attempts. Desired
	// initContainers, containers and volumes belong to Spec.
	Containers   *models.JSON
	Capabilities *models.JSON
	SN           string `gorm:"column:sn;size:128"`
	Hostname     string `gorm:"size:255"`
	LocalIP      *models.JSON
	PublicIPv4   string `gorm:"column:public_ipv4;size:15"`
	PublicIPv6   string `gorm:"column:public_ipv6;size:45"`
	Metrics      *models.JSON
	ObservedAt   *int64
	TTLMinutes   *int
	ExpiresAt    *int64 `gorm:"index"`
	CreatedAt    int64
	UpdatedAt    int64
}

// NodeClosure is derived from Node.ParentNodeID. A node has a depth-zero
// path to itself. Check nodes.namespace on both ends.
type legacyNodeClosure struct {
	AncestorID   string `gorm:"size:128;not null;primaryKey;index:v2_node_closure_down,priority:1;index:v2_node_closure_up,priority:3"`
	DescendantID string `gorm:"size:128;not null;primaryKey;index:v2_node_closure_down,priority:3;index:v2_node_closure_up,priority:1"`
	Depth        int    `gorm:"not null;index:v2_node_closure_down,priority:2;index:v2_node_closure_up,priority:2;check:v2_node_closure_depth,(depth = 0 AND ancestor_id = descendant_id) OR (depth > 0 AND ancestor_id <> descendant_id)"`
}

type legacyClient struct {
	Category string `gorm:"size:32;not null;default:''"`
	// Unverified registrations have no node. A node can have many registrations.
	NodeID        *string `gorm:"size:128;index:v2_clients_node_namespace,priority:1"`
	Metrics       *models.JSON
	SN            string      `gorm:"column:sn;size:128;not null;default:''"`
	Hostname      string      `gorm:"size:255;not null;default:''"`
	LocalIP       models.JSON `gorm:"not null;default:('[]')"`
	PublicIPv4    string      `gorm:"column:public_ipv4;size:15;not null;default:''"`
	PublicIPv6    string      `gorm:"column:public_ipv6;size:45;not null;default:''"`
	Namespace     string      `gorm:"size:128;not null;default:default;index;index:v2_clients_node_namespace,priority:2"`
	ClientVersion string      `gorm:"size:128;not null;default:''"`
	PublicKeyHash *string     `gorm:"size:64;uniqueIndex:v2_clients_public_key"`
	ID            string      `gorm:"size:128;primaryKey"`
	UserID        string      `gorm:"size:128;not null"`
	Name          models.Text `gorm:"not null"`
	Status        string      `gorm:"size:16;not null;default:pending"`
	LastSeenAt    *int64
	CreatedAt     int64 `gorm:"autoCreateTime:false;not null"`
}

func legacyModels() []any {
	var list []any
	for _, m := range DataModels() {
		switch m.(type) {
		case *models.Provider:
			continue
		case *models.NodePending:
			m = &legacyClient{}
		case *models.Node:
			m = &legacyNode{}
		case *models.NodeClosure:
			m = &legacyNodeClosure{}
		case *models.NodePort:
			list = append(list, &legacyDeviceCapability{}, &legacyDevicePort{}, &legacyDevicePortEvent{})
			continue
		}
		list = append(list, m)
	}
	return list
}

type legacyDeviceCapability struct {
	Namespace  string `gorm:"size:128;not null;default:default;index"`
	DeviceID   string `gorm:"size:128;primaryKey"`
	Capability string `gorm:"size:128;primaryKey"`
}

type legacyDevicePort struct {
	ID                   string `gorm:"size:32;primaryKey"`
	Namespace            string `gorm:"size:128;not null;index"`
	DeviceID             string `gorm:"size:128;not null;uniqueIndex:v2_import_ports_target"`
	Port                 int    `gorm:"not null;uniqueIndex:v2_import_ports_target"`
	Name                 string `gorm:"size:128;not null"`
	Enabled              bool   `gorm:"not null"`
	TTLMinutes           int    `gorm:"not null;default:0"`
	ExpiresAt            int64  `gorm:"not null;default:0;index"`
	ConversationID       string `gorm:"size:128;not null;default:'';index"`
	ParentConversationID string `gorm:"size:128;not null;default:'';index"`
	AgentID              string `gorm:"size:128;not null;default:''"`
	ParentAgentID        string `gorm:"size:128;not null;default:''"`
	CreatedAt            int64  `gorm:"autoCreateTime:false;not null"`
	UpdatedAt            int64  `gorm:"autoUpdateTime:false;not null"`
}

// legacyDevicePortEvent snapshots the target independently of the actor and survives deletion.
type legacyDevicePortEvent struct {
	ID                   int64  `gorm:"primaryKey;autoIncrement;index:v2_port_event_device,priority:3"`
	Namespace            string `gorm:"size:128;not null;index:v2_port_event_device,priority:1"`
	DeviceID             string `gorm:"size:128;not null;index:v2_port_event_device,priority:2"`
	PortID               string `gorm:"size:32;not null;index"`
	Port                 int    `gorm:"not null"`
	Name                 string `gorm:"size:128;not null"`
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

func (legacyDevicePort) TableName() string       { return "v2_import_device_ports" }
func (legacyDevicePortEvent) TableName() string  { return "v2_import_device_port_events" }
func (legacyDeviceCapability) TableName() string { return "v2_import_device_capabilities" }
