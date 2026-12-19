package models

// ID is the canonical serial. ClientID is a globally unique route for
// authenticated dispatch, never a substitute for (namespace, id).
type Node struct {
	Namespace       string  `gorm:"size:128;primaryKey;uniqueIndex:v2_node_name;index:v2_nodes_category"`
	ID              string  `gorm:"size:128;primaryKey"`
	Name            string  `gorm:"size:253;not null;uniqueIndex:v2_node_name"`
	Category        string  `gorm:"size:32;not null;default:'';index:v2_nodes_category"`
	Owner           string  `gorm:"size:128;not null"`
	ParentNodeID    *string `gorm:"size:128;index:v2_node_parent;check:v2_node_not_self,parent_node_id <> id"`
	Type            string  `gorm:"size:32;not null"`
	Provider        string  `gorm:"size:32;not null"`
	CloudProfileRef *string `gorm:"size:128"`
	CreatedBy       string  `gorm:"size:16;not null;default:human"`
	Controllable    bool    `gorm:"not null"`
	Schedulable     bool    `gorm:"not null"`

	ClientID            *string `gorm:"size:128;uniqueIndex:v2_node_client"`
	ClientPublicKeyHash *string `gorm:"size:64;uniqueIndex:v2_node_key"`
	ClientStatus        string  `gorm:"size:16;not null;default:''"`
	ClientVersion       string  `gorm:"size:128"`
	ClientLastSeenAt    *int64
	Hostname            string `gorm:"size:255"`
	Capabilities        JSON   `gorm:"not null;default:('[]')"`
	LocalIP             JSON   `gorm:"not null;default:('[]')"`
	PublicIPv4          string `gorm:"column:public_ipv4;size:15"`
	PublicIPv6          string `gorm:"column:public_ipv6;size:45"`
	Metrics             *JSON

	Spec      *JSON
	Status    NodeStatus
	Phase     string `gorm:"size:32;not null;default:Unknown"`
	ExpiresAt *int64 `gorm:"index:v2_node_expiry"`
	CreatedAt int64
	UpdatedAt int64
}

type NodeClosure struct {
	Namespace    string `gorm:"size:128;primaryKey;default:default;index:v2_tree_down,priority:1;index:v2_tree_up,priority:1"`
	AncestorID   string `gorm:"size:128;primaryKey;index:v2_tree_down,priority:2;index:v2_tree_up,priority:4"`
	DescendantID string `gorm:"size:128;primaryKey;index:v2_tree_down,priority:4;index:v2_tree_up,priority:2"`
	Depth        int    `gorm:"not null;index:v2_tree_down,priority:3;index:v2_tree_up,priority:3;check:v2_tree_depth,(depth = 0 AND ancestor_id = descendant_id) OR (depth > 0 AND ancestor_id <> descendant_id)"`
}
