package agentuse

import "context"

// DevicePortRequest configures an HTTP service on the device's IPv4 loopback.
type DevicePortRequest struct {
	Access     []AccessGrant `json:"access,omitzero" nullable:"false"`
	TTLMinutes *int          `json:"ttl_minutes,omitempty" minimum:"0" maximum:"525600"`
	Name       string        `json:"name,omitempty" maxLength:"128"`
	Port       int           `json:"port" minimum:"1" maximum:"65535"`
	Enabled    *bool         `json:"enabled,omitempty"`
}

type DevicePort struct {
	Workload             bool   `json:"-"`
	NodeID               string `json:"node_id,omitempty"`
	AccessInfo           `gorm:"-"`
	TTLMinutes           int    `json:"ttl_minutes"`
	ExpiresAt            int64  `json:"expires_at"`
	ConversationID       string `json:"conversation_id,omitempty"`
	ParentConversationID string `json:"parent_conversation_id,omitempty"`
	AgentID              string `json:"agent_id,omitempty"`
	DevicePath           string `json:"device_path,omitempty"`
	ID                   string `json:"id"`
	DeviceID             string `json:"device_id"`
	Name                 string `json:"name"`
	Port                 int    `json:"port"`
	Enabled              bool   `json:"enabled"`

	Online    bool   `json:"online"`
	URL       string `json:"url,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type DevicePorts struct {
	Available bool         `json:"available"`
	Ports     []DevicePort `json:"ports"`
}

func (c *Client) ListDevicePorts(ctx context.Context, deviceID string) (DevicePorts, error) {
	var out DevicePorts
	err := c.do(ctx, "", "GET", "/api/devices/"+esc(deviceID)+"/ports", nil, &out)
	return out, err
}

func (c *Client) CreateDevicePort(ctx context.Context, deviceID string, req DevicePortRequest) (DevicePort, error) {
	var out DevicePort
	err := c.do(ctx, "", "POST", "/api/devices/"+esc(deviceID)+"/ports", req, &out)
	return out, err
}

func (c *Client) UpdateDevicePort(ctx context.Context, deviceID, id string, req DevicePortRequest) (DevicePort, error) {
	var out DevicePort
	err := c.do(ctx, "", "PUT", "/api/devices/"+esc(deviceID)+"/ports/"+esc(id), req, &out)
	return out, err
}

func (c *Client) DeleteDevicePort(ctx context.Context, deviceID, id string) error {
	return c.do(ctx, "", "DELETE", "/api/devices/"+esc(deviceID)+"/ports/"+esc(id), nil, nil)
}

type ReportRunNodeRequest struct {
	Type        string `json:"type" enum:"process,container"`
	Name        string `json:"name,omitempty" maxLength:"63"`
	PID         int32  `json:"pid,omitempty"`
	Provider    string `json:"provider,omitempty"`
	ContainerID string `json:"container_id,omitempty"`
}
type ReportedNode struct {
	NodeID       string `json:"node_id"`
	Name         string `json:"name"`
	ParentNodeID string `json:"parent_node_id"`
}

func (c *Client) ReportRunNode(ctx context.Context, conversation string, req ReportRunNodeRequest) (ReportedNode, error) {
	var out ReportedNode
	err := c.do(ctx, "", "POST", "/api/conversations/"+esc(conversation)+"/nodes/report", req, &out)
	return out, err
}

type OpenRunPortRequest struct {
	NodeID     string `json:"node_id"`
	Port       int    `json:"port" minimum:"1" maximum:"65535"`
	Name       string `json:"name,omitempty" maxLength:"128"`
	TTLMinutes *int   `json:"ttl_minutes,omitempty" minimum:"1" maximum:"1440"`
}

type DevicePortEvent struct {
	NodeID   string `json:"node_id,omitempty"`
	ID       string `json:"id"`
	DeviceID string `json:"device_id"`
	PortID   string `json:"port_id"`
	Port     int    `json:"port"`
	Name     string `json:"name"`

	TTLMinutes           int    `json:"ttl_minutes"`
	ExpiresAt            int64  `json:"expires_at"`
	Action               string `json:"action" enum:"create,open,renew,update,close,delete,reset,device_deleted,expire,preview,exit"`
	ActorType            string `json:"actor_type" enum:"human,ai,system"`
	UserID               string `json:"user_id,omitempty"`
	AgentID              string `json:"agent_id,omitempty"`
	RunID                string `json:"run_id,omitempty"`
	ActorDeviceID        string `json:"actor_device_id,omitempty"`
	ActorConversationID  string `json:"actor_conversation_id,omitempty"`
	ConversationID       string `json:"conversation_id,omitempty"`
	ParentConversationID string `json:"parent_conversation_id,omitempty"`
	CreatedAt            int64  `json:"created_at"`
}

func (c *Client) DevicePortHistory(ctx context.Context, device string) ([]DevicePortEvent, error) {
	out := []DevicePortEvent{}
	err := c.do(ctx, "", "GET", "/api/devices/"+esc(device)+"/ports/history", nil, &out)
	return out, err
}
func (c *Client) OpenRunPort(ctx context.Context, conversation string, req OpenRunPortRequest) (DevicePort, error) {
	var out DevicePort
	err := c.do(ctx, "", "POST", "/api/conversations/"+esc(conversation)+"/ports", req, &out)
	return out, err
}
func (c *Client) ListRunPorts(ctx context.Context, conversation string) ([]DevicePort, error) {
	out := []DevicePort{}
	err := c.do(ctx, "", "GET", "/api/conversations/"+esc(conversation)+"/ports", nil, &out)
	return out, err
}
func (c *Client) CloseRunPort(ctx context.Context, conversation, id string) (DevicePort, error) {
	var out DevicePort
	err := c.do(ctx, "", "POST", "/api/conversations/"+esc(conversation)+"/ports/"+esc(id)+"/close", nil, &out)
	return out, err
}
