package hub

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

var errModelsUnavailable = errors.New("runtime model list unavailable")

// A query belongs to one authenticated connection. Never replay it on reconnect.
func (h *Hub) RuntimeModels(ctx context.Context, deviceID, harness string) (*agentuse.RuntimeModels, error) {
	req := protocol.Message{Type: protocol.TypeHarnessModels, ID: "models:" + uuid.NewString(), ModelHarness: harness}
	reply := make(chan protocol.Message, 1)
	h.mu.Lock()
	c := h.conns[deviceID]
	if c == nil || c.d.WorkspaceID != workspace.ID(ctx) || c.modelQueries == nil || len(c.modelQueries) >= 4 {
		h.mu.Unlock()
		return nil, errModelsUnavailable
	}
	c.modelQueries[req.ID] = reply
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(c.modelQueries, req.ID)
		h.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// HTTP cancellation must not interrupt a write and close the shared device socket.
	if err := c.send(context.WithoutCancel(ctx), req); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errModelsUnavailable
	case m := <-reply:
		if m.ModelHarness != harness || m.Status != protocol.AckOK || m.ModelList == nil || m.ModelList.Models == nil {
			return nil, errModelsUnavailable
		}
		return m.ModelList, nil
	}
}

func (h *Hub) receiveModels(c *deviceConn, m protocol.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if reply := c.modelQueries[m.ID]; reply != nil {
		delete(c.modelQueries, m.ID)
		reply <- m
	}
}
