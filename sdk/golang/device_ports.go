package agentuse

import "context"

// DevicePortRequest configures an HTTP service on the device's IPv4 loopback.
type DevicePortRequest struct {
	Name       string           `json:"name,omitempty" maxLength:"128"`
	Port       int              `json:"port" minimum:"1" maximum:"65535"`
	Enabled    *bool            `json:"enabled,omitempty"`
	Visibility DeviceVisibility `json:"visibility,omitempty" enum:"private,workspace"`
}

type DevicePort struct {
	ID         string           `json:"id"`
	DeviceID   string           `json:"device_id"`
	Name       string           `json:"name"`
	Port       int              `json:"port"`
	Enabled    bool             `json:"enabled"`
	Visibility DeviceVisibility `json:"visibility" enum:"private,workspace"`
	Online     bool             `json:"online"`
	URL        string           `json:"url,omitempty"`
	CreatedAt  int64            `json:"created_at"`
	UpdatedAt  int64            `json:"updated_at"`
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
