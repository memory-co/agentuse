// Package nodequery shares read-only node queries across Server services.
// Callers supply the current connection or transaction and apply their own access scope.
package nodequery

import (
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// Client is the read-only inventory projection of enrolled and pending nodes.
type Client struct {
	ID, Namespace, UserID, Category, Status, ClientVersion, SN, Hostname string
	PublicIPv4                                                           string `gorm:"column:public_ipv4"`
	PublicIPv6                                                           string `gorm:"column:public_ipv6"`
	Name                                                                 models.Text
	TargetLocked                                                         bool
	NodeID                                                               *string
	Metrics                                                              *models.JSON
	Capabilities                                                         models.JSON
	LocalIP                                                              models.JSON
	LastSeenAt                                                           *int64
	CreatedAt                                                            int64
}

// Registered never includes setup keys. Use it for authentication and dispatch.
func Registered(db *gorm.DB) *gorm.DB {
	return db.Model(&models.Node{}).Where("client_id IS NOT NULL AND client_public_key_hash IS NOT NULL")
}

const clientColumns = `client_id AS id, namespace, owner AS user_id, name, category, id AS node_id,
 client_status AS status, client_version, client_last_seen_at AS last_seen_at, created_at,
 id AS sn, hostname, local_ip, public_ipv4, public_ipv6, metrics, capabilities, TRUE AS target_locked`

// RegisteredClient scans the same display fields without reading pending requests.
func RegisteredClient(db *gorm.DB) *gorm.DB {
	return Registered(db).Select(clientColumns)
}

// Clients keeps both branches namespace-scoped before applying list filters.
// Never project credential hashes into an inventory query.
func Clients(db *gorm.DB, namespace string) *gorm.DB {
	return db.Table(`(SELECT `+clientColumns+` FROM v2_nodes
 WHERE namespace=? AND client_id IS NOT NULL AND client_public_key_hash IS NOT NULL
 UNION ALL
 SELECT client_id, namespace, owner, name, category, target_node_id, 'pending', '', NULL,
 created_at, '', '', NULL, '', '', NULL, NULL, target_locked
 FROM v2_node_pendings WHERE namespace=?) AS clients`, namespace, namespace)
}

// Previews resolves only proxy routes pinned to a TCP target on the same node.
// The ingress ID identifies the preview, while target_id identifies the port.
func Previews(db *gorm.DB) *gorm.DB {
	return db.Table(`(SELECT i.id, i.namespace, i.node_id, i.device_id, i.port_id AS target_id, p.port,
 i.display_name AS name, (i.desired_state='Open') AS enabled, i.ttl_minutes,
 COALESCE(i.expires_at,0) AS expires_at, i.conversation_id, i.parent_conversation_id,
 i.agent_id, i.parent_agent_id, i.created_at, i.updated_at
 FROM v2_ingresses i JOIN v2_node_ports p
 ON p.namespace=i.namespace AND p.node_id=i.node_id AND p.id=i.port_id
 WHERE i.type='agentuse-proxy' AND i.preview_id=i.id AND p.protocol='TCP') AS dp`)
}
