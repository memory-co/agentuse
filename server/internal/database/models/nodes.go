package models

// Node is one server-wide host or workload. A Docker/Podman group is a
// single node. ParentNodeID describes placement, CreatedByNodeID provenance.
type Node struct {
	ID                    string  `gorm:"size:128;primaryKey"`
	ParentNodeID          *string `gorm:"size:128;index;check:nodes_not_self,parent_node_id <> id"`
	ManagementWorkspaceID *string `gorm:"size:128;index"`
	Type                  string  `gorm:"size:32;not null"`
	Provider              string  `gorm:"size:32;not null"`
	ProviderID            *string `gorm:"size:128;index"`
	Management            string  `gorm:"size:16;not null;default:observed;check:nodes_management,management IN ('observed','managed')"`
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
	Phase              string `gorm:"size:32;not null;default:Unknown"`
	Conditions         *JSON
	Capabilities       *JSON
	SN                 string `gorm:"column:sn;size:128"`
	Hostname           string `gorm:"size:255"`
	LocalIP            *JSON
	PublicIPv4         string `gorm:"column:public_ipv4;size:15"`
	PublicIPv6         string `gorm:"column:public_ipv6;size:45"`
	Metrics            *JSON
	ObservedAt         *int64
	TTLMinutes         *int
	ExpiresAt          *int64 `gorm:"index"`
	CreatedAt          int64
	UpdatedAt          int64
}

// NodeClosure is derived from Node.ParentNodeID. A node has a depth-zero
// path to itself. Access checks use NodeWorkspace, never a path alone.
type NodeClosure struct {
	AncestorID   string `gorm:"size:128;not null;primaryKey;index:node_closure_down,priority:1;index:node_closure_up,priority:3"`
	DescendantID string `gorm:"size:128;not null;primaryKey;index:node_closure_down,priority:3;index:node_closure_up,priority:1"`
	Depth        int    `gorm:"not null;index:node_closure_down,priority:2;index:node_closure_up,priority:2;check:node_closure_depth,(depth = 0 AND ancestor_id = descendant_id) OR (depth > 0 AND ancestor_id <> descendant_id)"`
}

func (NodeClosure) TableName() string { return "node_closure" }

// NodeWorkspace.ID is the namespace-local metadata.uid. Re-creating a
// projection cannot inherit references or grants from a former namesake.
type NodeWorkspace struct {
	ID          string `gorm:"size:128;primaryKey"`
	WorkspaceID string `gorm:"size:128;not null;uniqueIndex:node_workspace_name;uniqueIndex:node_workspace_target"`
	NodeID      string `gorm:"size:128;not null;uniqueIndex:node_workspace_target;index"`
	Name        string `gorm:"size:253;not null;uniqueIndex:node_workspace_name"`
	Owner       string `gorm:"size:128;not null"`
	Role        string `gorm:"size:32;not null"`
	CreatedAt   int64
	UpdatedAt   int64
}

// NodeProvider stores references to credentials, never their values.
type NodeProvider struct {
	ID            string `gorm:"size:128;primaryKey"`
	WorkspaceID   string `gorm:"size:128;not null;uniqueIndex:node_provider_name"`
	Name          string `gorm:"size:253;not null;uniqueIndex:node_provider_name"`
	Provider      string `gorm:"size:32;not null"`
	Account       string `gorm:"size:191;not null"`
	Region        string `gorm:"size:128"`
	CredentialRef string `gorm:"size:255;not null"`
	Config        *JSON
	Owner         string `gorm:"size:128;not null"`
	LastSyncAt    *int64
	CreatedAt     int64
	UpdatedAt     int64
}

// NodeIdentity records verified external identities. IdentityHash covers
// provider, account/host, scope/runtime, resource kind and canonical ID.
// Workspace and discovery profile are deliberately excluded.
type NodeIdentity struct {
	IdentityHash string `gorm:"size:64;primaryKey"`
	NodeID       string `gorm:"size:128;not null;index"`
	Provider     string `gorm:"size:32;not null"`
	Account      string `gorm:"size:191"`
	Scope        string `gorm:"size:255"`
	Kind         string `gorm:"size:64;not null"`
	ExternalID   Text   `gorm:"not null"`
	Sources      *JSON
	VerifiedAt   int64 `gorm:"not null"`
	ObservedAt   int64 `gorm:"not null"`
}
