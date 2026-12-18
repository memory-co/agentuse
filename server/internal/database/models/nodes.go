package models

// Node is one host or workload in a single workspace. A Docker/Podman group is a
// single node. ParentNodeID describes placement, CreatedByNodeID provenance.
type Node struct {
	ID              string  `gorm:"size:128;primaryKey"`
	ParentNodeID    *string `gorm:"size:128;index;check:nodes_not_self,parent_node_id <> id"`
	WorkspaceID     string  `gorm:"size:128;not null;default:default;uniqueIndex:nodes_workspace_name;uniqueIndex:nodes_external_identity"`
	Name            string  `gorm:"size:253;not null;default:'';uniqueIndex:nodes_workspace_name"`
	Owner           string  `gorm:"size:128;not null;default:''"`
	Type            string  `gorm:"size:32;not null"`
	Provider        string  `gorm:"size:32;not null"`
	CloudProfileRef *string `gorm:"size:128"`
	// IdentityHash covers provider, account/host, scope, kind and external
	// ID. Multiple profiles discovering a node in this workspace share it.
	IdentityHash     *string `gorm:"size:64;uniqueIndex:nodes_external_identity"`
	ExternalIdentity *JSON
	Management       string `gorm:"size:16;not null;default:observed;check:nodes_management,management IN ('observed','managed')"`
	// Policy on this child's direct parent edge. No database ON DELETE CASCADE:
	// the service must revoke ingress and confirm runtime cleanup first.
	DeletionPolicy       string  `gorm:"size:16;not null;default:restrict;check:nodes_deletion_policy,deletion_policy = 'restrict' OR (deletion_policy = 'cascade' AND management = 'managed' AND parent_node_id IS NOT NULL)"`
	CreatedByNodeID      *string `gorm:"size:128"`
	CreatedByRunID       *string `gorm:"size:128"`
	CreatedBy            string  `gorm:"size:128"`
	ConversationID       *string `gorm:"size:128;index"`
	ParentConversationID *string `gorm:"size:128;index"`

	// Provider-specific spec includes volumes, initContainers and containers.
	Spec               *JSON
	DesiredState       string `gorm:"size:32"`
	Generation         int64  `gorm:"not null;default:1"`
	ObservedGeneration int64  `gorm:"not null"`
	RuntimeRevision    int64  `gorm:"not null"`
	Runtime            *JSON
	Ports              NodePorts
	Phase              string `gorm:"size:32;not null;default:Unknown"`
	Conditions         *JSON
	// Components stores observed Server/Client installations, never credentials.
	Components *JSON
	// Containers stores member status and previous attempts. Desired
	// initContainers, containers and volumes belong to Spec.
	Containers   *JSON
	Capabilities *JSON
	SN           string `gorm:"column:sn;size:128"`
	Hostname     string `gorm:"size:255"`
	LocalIP      *JSON
	PublicIPv4   string `gorm:"column:public_ipv4;size:15"`
	PublicIPv6   string `gorm:"column:public_ipv6;size:45"`
	Metrics      *JSON
	ObservedAt   *int64
	TTLMinutes   *int
	ExpiresAt    *int64 `gorm:"index"`
	CreatedAt    int64
	UpdatedAt    int64
}

// NodeClosure is derived from Node.ParentNodeID. A node has a depth-zero
// path to itself. Check nodes.workspace_id on both ends.
type NodeClosure struct {
	AncestorID   string `gorm:"size:128;not null;primaryKey;index:node_closure_down,priority:1;index:node_closure_up,priority:3"`
	DescendantID string `gorm:"size:128;not null;primaryKey;index:node_closure_down,priority:3;index:node_closure_up,priority:1"`
	Depth        int    `gorm:"not null;index:node_closure_down,priority:2;index:node_closure_up,priority:2;check:node_closure_depth,(depth = 0 AND ancestor_id = descendant_id) OR (depth > 0 AND ancestor_id <> descendant_id)"`
}

func (NodeClosure) TableName() string { return "node_closure" }
