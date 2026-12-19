package models

// Client represents a single authenticated registration, optionally bound to a Node.
type Client struct {
	// Unverified registrations have no node. A node can have many registrations.
	NodeID               *string `gorm:"size:128;index:v2_clients_node_namespace,priority:1"`
	Metrics              *JSON
	SN                   string  `gorm:"column:sn;size:128;not null;default:''"`
	Hostname             string  `gorm:"size:255;not null;default:''"`
	LocalIP              JSON    `gorm:"not null;default:('[]')"`
	PublicIPv4           string  `gorm:"column:public_ipv4;size:15;not null;default:''"`
	PublicIPv6           string  `gorm:"column:public_ipv6;size:45;not null;default:''"`
	Namespace            string  `gorm:"size:128;not null;default:default;index;index:v2_clients_node_namespace,priority:2"`
	ClientVersion        string  `gorm:"size:128;not null;default:''"`
	PublicKeyHash        *string `gorm:"size:64;uniqueIndex:v2_clients_public_key"`
	CredentialGeneration int64   `gorm:"not null;default:1"`
	ID                   string  `gorm:"size:128;primaryKey"`
	UserID               string  `gorm:"size:128;not null"`
	Name                 Text    `gorm:"not null"`
	KeyHash              *string `gorm:"size:64;uniqueIndex:v2_clients_key"`
	SetupToken           *string `gorm:"size:64;uniqueIndex:v2_clients_setup_token"`
	Status               string  `gorm:"size:16;not null;default:pending"`
	LastSeenAt           *int64
	CreatedAt            int64 `gorm:"autoCreateTime:false;not null"`
}
