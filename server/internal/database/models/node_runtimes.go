package models

// NodeRuntime identifies one incarnation. Reusing a name or endpoint never
// makes an ingress for an older revision valid for this one.
type NodeRuntime struct {
	NodeID          string `gorm:"size:128;primaryKey"`
	RuntimeRevision int64  `gorm:"primaryKey;autoIncrement:false"`
	Generation      int64  `gorm:"not null"`
	ExternalID      Text
	SandboxID       string `gorm:"size:255"`
	Endpoints       *JSON
	Phase           string `gorm:"size:32;not null"`
	StartedAt       *int64
	ObservedAt      *int64
	ReleasedAt      *int64
}

// NodeContainer stores attempts for regular init, native sidecar and app
// members. Attempts survive restarts for status and previous-log queries.
type NodeContainer struct {
	NodeID          string `gorm:"size:128;primaryKey"`
	RuntimeRevision int64  `gorm:"primaryKey;autoIncrement:false"`
	Name            string `gorm:"size:63;primaryKey"`
	Attempt         int    `gorm:"primaryKey;autoIncrement:false"`
	Role            string `gorm:"size:16;not null"`
	InitOrder       *int
	Image           Text   `gorm:"not null"`
	ImageDigest     string `gorm:"size:128"`
	ContainerID     string `gorm:"size:255"`
	State           string `gorm:"size:32;not null"`
	Ready           bool   `gorm:"not null"`
	Started         bool   `gorm:"not null"`
	ExitCode        *int
	Reason          Text
	LogFileUseID    *string `gorm:"size:128"`
	StartedAt       *int64
	FinishedAt      *int64
	ObservedAt      int64
}

// NodePort is a declaration in the group's shared network namespace.
// Host listeners and public addresses belong to ingress bindings.
type NodePort struct {
	ID            string `gorm:"size:128;primaryKey"`
	NodeID        string `gorm:"size:128;not null;uniqueIndex:node_port_name;uniqueIndex:node_port_endpoint"`
	ContainerName string `gorm:"size:63"`
	Name          string `gorm:"size:63;not null;uniqueIndex:node_port_name"`
	Protocol      string `gorm:"size:16;not null;default:TCP;uniqueIndex:node_port_endpoint"`
	ContainerPort int    `gorm:"not null;uniqueIndex:node_port_endpoint;check:node_port_range,container_port BETWEEN 1 AND 65535"`
	Ready         bool   `gorm:"not null"`
	CreatedAt     int64
	UpdatedAt     int64
}
