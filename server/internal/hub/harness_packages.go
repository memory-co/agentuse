package hub

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/memory-co/agentuse/internal/adapterarchive"
	"github.com/memory-co/agentuse/internal/protocol"
)

// Selection is durable. Coalesce edits while a device is online and send the
// latest snapshot on its next heartbeat. A reconnect also gets one snapshot.
func (h *Hub) NotifyHarnessSelection(namespace string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.conns {
		if c.d.WorkspaceID == namespace {
			c.selectionPending.Store(true)
		}
	}
}

func (h *Hub) ackHeartbeat(ctx context.Context, c *deviceConn, id string) error {
	ack := protocol.Message{Type: protocol.TypeAck, ID: id, Status: protocol.AckOK}
	if c.capacity.ManagedHarnesses && c.selectionPending.Swap(false) {
		if err := h.addSelection(ctx, &ack); err != nil {
			// An unavailable catalog must not disconnect a working device.
			h.log.Printf("harness selection for device %s: %v", c.d.ID, err)
		}
	}
	return c.send(ctx, ack)
}

func (h *Hub) serveHarnessPackages(ctx context.Context, device *deviceConn, first protocol.Message) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for request := first; request.Type == protocol.TypeHarnessPackage; {
		if request.Status != "" || len(request.HarnessArchive) != 0 {
			return
		}
		if _, err := h.service.DeviceService.AuthenticateCertificate(ctx, device.peer); err != nil {
			return
		}
		response := protocol.Message{Type: request.Type, ID: request.ID, Operation: request.Operation, Status: protocol.AckOK}
		if err := h.harnessPackage(ctx, request, &response); err != nil {
			h.log.Printf("harness package for device %s: %v", device.d.ID, err)
			response.Status, response.Error = protocol.AckError, "harness package unavailable"
		}
		if err := device.send(ctx, response); err != nil {
			return
		}
		if err := device.channel.Read(ctx, &request); err != nil {
			return
		}
	}
}

func (h *Hub) addSelection(ctx context.Context, response *protocol.Message) error {
	rows, err := h.service.HarnessService.Selected(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		release := row.Versions[0]
		response.HarnessPackages = append(response.HarnessPackages, protocol.HarnessPackage{
			HarnessID: row.ID, Name: row.Name, VersionID: release.ID, Version: release.Version, Revision: release.Revision,
			SHA256: release.SHA256, SizeBytes: release.SizeBytes, Platforms: release.Platforms,
		})
	}
	return nil
}

func (h *Hub) harnessPackage(ctx context.Context, request protocol.Message, response *protocol.Message) error {
	// Older Clients use the same authenticated channel to request the list.
	if request.Operation == "list" {
		return h.addSelection(ctx, response)
	}
	if request.Operation != "download" {
		return errors.New("unknown harness operation")
	}
	release, body, err := h.service.HarnessService.Open(ctx, request.HarnessVersionID)
	if err != nil {
		return err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, adapterarchive.MaxArchive+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) != release.SizeBytes || len(raw) > adapterarchive.MaxArchive {
		return errors.New("invalid harness package size")
	}
	response.HarnessArchive = raw
	return nil
}
