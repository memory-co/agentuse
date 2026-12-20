package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/service/node"
)

func (h *Hub) ExecuteNode(ctx context.Context, id string, cmd rt.Command) (rt.Report, error) {
	var out rt.Report
	h.mu.Lock()
	c := h.conns[id]
	h.mu.Unlock()
	localProcess := cmd.Action == "inspect" && cmd.Spec.Type == rt.TypeProcess && cmd.Spec.Provider == "local"
	if c == nil || c.d.WorkspaceID != workspace.ID(ctx) || (!localProcess && !slices.Contains(c.nodeDrivers, cmd.Spec.Provider)) {
		return out, node.ErrOffline
	}
	payload, err := json.Marshal(cmd)
	if err != nil {
		return out, err
	}
	msg := protocol.Message{Type: protocol.TypeNode, ID: "n:" + uuid.NewString(), NodePayload: payload}
	done := make(chan protocol.Message, 1)
	c.nodeRequests.Store(msg.ID, done)
	defer c.nodeRequests.Delete(msg.ID)
	if err := c.send(ctx, msg); err != nil {
		return out, node.ErrOffline
	}
	select {
	case <-ctx.Done():
		return out, ctx.Err()
	case <-c.disconnected:
		return out, node.ErrOffline
	case reply := <-done:
		if reply.Error != "" {
			return out, errors.New(reply.Error)
		}
		err = json.Unmarshal(reply.NodePayload, &out)
		if err == nil && out.Phase != "Running" && out.Phase != "Stopped" && out.Phase != "Succeeded" && out.Phase != "Failed" && cmd.Action != "logs" {
			err = errors.New("invalid runtime phase")
		}
		return out, err
	}
}
