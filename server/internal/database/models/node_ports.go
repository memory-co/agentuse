package models

// NodePort describes a target, independent of how many routes expose it.
// Declared ports belong to the node spec. Temporary targets live until their last route is removed.
type NodePort struct {
	ID            string `gorm:"size:128;primaryKey" json:"id"`
	Namespace     string `gorm:"size:128;not null;uniqueIndex:v2_node_ports_target" json:"-"`
	NodeID        string `gorm:"size:128;not null;uniqueIndex:v2_node_ports_target" json:"-"`
	Protocol      string `gorm:"size:8;not null;default:TCP;uniqueIndex:v2_node_ports_target;check:v2_port_protocol,protocol IN ('TCP','UDP')" json:"protocol"`
	ContainerPort int    `gorm:"column:port;not null;uniqueIndex:v2_node_ports_target;check:v2_port_range,port BETWEEN 1 AND 65535" json:"containerPort"`
	Name          string `gorm:"size:128;not null" json:"name"`
	ContainerName string `gorm:"size:128" json:"containerName,omitempty"`
	Declared      bool   `gorm:"not null" json:"-"`
	CreatedAt     int64  `json:"-"`
	UpdatedAt     int64  `json:"-"`
	Ready         bool   `gorm:"-" json:"ready"`
}

func (NodePort) TableName() string { return TablePrefix + "node_ports" }
