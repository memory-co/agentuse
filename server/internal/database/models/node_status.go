package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// NodeStatus persists the runtime revision alongside its command and report.
// The API projects only the fields visible to the caller.
type NodeStatus struct {
	Generation         int64     `json:"generation"`
	ObservedGeneration int64     `json:"observedGeneration"`
	Ports              NodePorts `json:"ports,omitempty"`
	Conditions         []string  `json:"conditions,omitempty"`
	CloudIdentity      []string  `json:"cloudIdentity,omitempty"`
	RuntimeRevision    int64     `json:"runtimeRevision"`
	DeviceID           string    `json:"deviceID,omitempty"`
	OperationID        string    `json:"operationID,omitempty"`
	Pending            string    `json:"pending,omitempty"`
	RetryAt            int64     `json:"retryAt,omitempty"`
	Report             rt.Report `json:"report"`
}

func (NodeStatus) GormDataType() string { return "json" }
func (NodeStatus) GormDBDataType(db *gorm.DB, f *schema.Field) string {
	return JSON("").GormDBDataType(db, f)
}

func (s NodeStatus) Value() (driver.Value, error) {
	if _, err := s.Ports.Value(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(s)
	return string(raw), err
}

func (s *NodeStatus) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
		*s = NodeStatus{}
		return nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return fmt.Errorf("unsupported node status type %T", value)
	}
	var next NodeStatus
	if err := json.Unmarshal(raw, &next); err != nil {
		return fmt.Errorf("invalid node status: %w", err)
	}
	*s = next
	return nil
}
