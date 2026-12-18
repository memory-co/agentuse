package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// NodePorts is one JSON column. Ingress targets the pair (node ID, port ID).
type NodePorts []NodePort

type NodePort struct {
	ID            string `json:"id"`
	ContainerName string `json:"containerName,omitempty"`
	Name          string `json:"name"`
	Protocol      string `json:"protocol"`
	ContainerPort int    `json:"containerPort"`
	Ready         bool   `json:"ready"`
}

func (NodePorts) GormDataType() string { return "json" }
func (NodePorts) GormDBDataType(db *gorm.DB, f *schema.Field) string {
	return JSON("").GormDBDataType(db, f)
}

// Validate the whole shared namespace before replacing any member ports.
func (ports NodePorts) Value() (driver.Value, error) {
	if ports == nil {
		return nil, nil
	}
	normalized := make(NodePorts, len(ports))
	ids, names, endpoints := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, p := range ports {
		if p.Protocol == "" {
			p.Protocol = "TCP"
		}
		p.Protocol = strings.ToUpper(p.Protocol)
		key := fmt.Sprintf("%s/%d", p.Protocol, p.ContainerPort)
		if p.ID == "" || p.Name == "" || p.ContainerPort < 1 || p.ContainerPort > 65535 || ids[p.ID] || names[p.Name] || endpoints[key] {
			return nil, fmt.Errorf("invalid or duplicate node port %q (%s)", p.Name, key)
		}
		ids[p.ID], names[p.Name], endpoints[key] = true, true, true
		normalized[i] = p
	}
	data, err := json.Marshal(normalized)
	return string(data), err
}

func (p *NodePorts) Scan(value any) error {
	switch data := value.(type) {
	case nil:
		*p = nil
		return nil
	case string:
		return json.Unmarshal([]byte(data), p)
	case []byte:
		return json.Unmarshal(data, p)
	default:
		return fmt.Errorf("invalid node ports value %T", value)
	}
}
