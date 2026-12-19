package models

// Client is the read-only inventory projection of enrolled and pending nodes.
type Client struct {
	ID, Namespace, UserID, Category, Status, ClientVersion, SN, Hostname string
	PublicIPv4                                                           string `gorm:"column:public_ipv4"`
	PublicIPv6                                                           string `gorm:"column:public_ipv6"`
	Name                                                                 Text
	TargetLocked                                                         bool
	NodeID, PublicKeyHash                                                *string
	Metrics                                                              *JSON
	Capabilities                                                         JSON
	LocalIP                                                              JSON
	LastSeenAt                                                           *int64
	CreatedAt                                                            int64
}

type NodePending struct {
	ClientPublicKeyHash string  `gorm:"size:64;primaryKey"`
	ClientID            string  `gorm:"size:128;not null;uniqueIndex"`
	Namespace           string  `gorm:"size:128;not null;uniqueIndex:v2_pending_target"`
	TargetLocked        bool    `gorm:"not null"` // A reset must never redirect an existing dispatch route.
	TargetNodeID        *string `gorm:"size:128;uniqueIndex:v2_pending_target"`
	Name                string  `gorm:"size:253;not null"`
	Category            string  `gorm:"size:32;not null"`
	Owner               string  `gorm:"size:128;not null"`
	CreatedAt           int64   `gorm:"autoCreateTime:false"`
	ExpiresAt           int64   `gorm:"not null;index"`
}

func (NodePending) TableName() string { return TablePrefix + "node_pendings" }
