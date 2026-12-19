package hub

import (
	"context"

	"github.com/google/uuid"

	"github.com/memory-co/agentuse/internal/protocol"
)

// Coalesce edits and read the full desired state on the connection loop.
// Offline devices get a fresh snapshot when they reconnect.
func (h *Hub) NotifyPorts(deviceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.conns[deviceID]; c != nil {
		select {
		case c.portsChanged <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) sendPorts(ctx context.Context, c *deviceConn) error {
	ports, err := h.service.IngressService.EnabledPorts(ctx, c.d.ID)
	if err != nil {
		h.log.Printf("device ports for %s: %v", c.d.ID, err)
		// Fail closed without taking down the control connection.
		ports = nil
	}
	msg := protocol.Message{Type: protocol.TypeDevicePorts, ID: "p:" + uuid.NewString()}
	for _, p := range ports {
		msg.Ports = append(msg.Ports, uint16(p.Port))
	}
	return c.send(ctx, msg)
}
